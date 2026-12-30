package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/klauspost/compress/zstd"
)

// SettingKeyRequestContentConfig 保存请求内容留存配置（JSON）。
const SettingKeyRequestContentConfig = "request_content_config"

const (
	requestContentDirName = "request_content"
	// 官方拒答请求单独存放，数量少，单条上限放宽到 4MB。
	requestContentRefusedDirName = "refused_requests"
	requestContentRefusedMaxBody = 4 << 20
	requestContentQueueSize      = 2048
	requestContentMaxBody        = 1 << 20 // 单条请求最多保存 1MB，超出截断
	requestContentConfigTTL      = 30 * time.Second
	requestContentForceCompress  = 24 * time.Hour // 一直不空闲时，超过该时长也强制压缩
	requestContentSettleDelay    = 2 * time.Minute
	requestContentSearchLimit    = 200
	requestContentExcerptRunes   = 300
)

// RequestContentConfig 是管理员可调的留存配置。
type RequestContentConfig struct {
	Enabled bool    `json:"enabled"`
	QuotaGB float64 `json:"quota_gb"`
	// 被官方拒答的请求单独保存，有自己的配额与天数，不受上面的配额清理影响。
	RefusedEnabled bool    `json:"refused_enabled"`
	RefusedQuotaGB float64 `json:"refused_quota_gb"`
	RefusedDays    int     `json:"refused_days"`
}

func DefaultRequestContentConfig() RequestContentConfig {
	return RequestContentConfig{Enabled: true, QuotaGB: 10, RefusedEnabled: true, RefusedQuotaGB: 5, RefusedDays: 365}
}

func (c *RequestContentConfig) normalize() {
	if c.QuotaGB <= 0 {
		c.QuotaGB = 10
	}
	if c.QuotaGB > 10240 {
		c.QuotaGB = 10240
	}
	if c.RefusedQuotaGB <= 0 {
		c.RefusedQuotaGB = 5
	}
	c.RefusedQuotaGB = min(c.RefusedQuotaGB, 10240)
	if c.RefusedDays <= 0 {
		c.RefusedDays = 365
	}
	c.RefusedDays = min(c.RefusedDays, 3650)
}

func (c RequestContentConfig) quotaBytes() int64 { return int64(c.QuotaGB * (1 << 30)) }

func (c RequestContentConfig) refusedQuotaBytes() int64 { return int64(c.RefusedQuotaGB * (1 << 30)) }

// RequestContentRecord 是落盘的一行（JSON Lines）。
type RequestContentRecord struct {
	Time       time.Time `json:"t"`
	RequestID  string    `json:"request_id"`
	UserID     int64     `json:"user_id"`
	UserEmail  string    `json:"user_email,omitempty"`
	APIKeyID   int64     `json:"api_key_id,omitempty"`
	APIKeyName string    `json:"api_key_name,omitempty"`
	GroupID    *int64    `json:"group_id,omitempty"`
	GroupName  string    `json:"group_name,omitempty"`
	Platform   string    `json:"platform,omitempty"`
	Endpoint   string    `json:"endpoint,omitempty"`
	Model      string    `json:"model,omitempty"`
	Protocol   string    `json:"protocol,omitempty"`
	BodyBytes  int       `json:"body_bytes"`
	Truncated  bool      `json:"truncated,omitempty"`
	Body       string    `json:"body,omitempty"`
	Excerpt    string    `json:"excerpt,omitempty"` // 仅检索结果使用，不落盘
	// 以下仅「官方拒答」留存使用。
	RefusalStatus   int    `json:"refusal_status,omitempty"`
	RefusalCategory string `json:"refusal_category,omitempty"`
	RefusalMessage  string `json:"refusal_message,omitempty"`
}

// RequestContentDay 是某一天的占用统计。
type RequestContentDay struct {
	Date         string `json:"date"`
	Bytes        int64  `json:"bytes"`
	Files        int    `json:"files"`
	Uncompressed int    `json:"uncompressed"`
}

type RequestContentStatus struct {
	Config     RequestContentConfig `json:"config"`
	Dir        string               `json:"dir"`
	UsedBytes  int64                `json:"used_bytes"`
	QuotaBytes int64                `json:"quota_bytes"`
	Days       []RequestContentDay  `json:"days"`
	Written    int64                `json:"written"`
	Dropped    int64                `json:"dropped"`
	Queued     int                  `json:"queued"`

	RefusedUsedBytes  int64               `json:"refused_used_bytes"`
	RefusedQuotaBytes int64               `json:"refused_quota_bytes"`
	RefusedDays       []RequestContentDay `json:"refused_days"`
	RefusedDropped    int64               `json:"refused_dropped"`
}

type RequestContentQuery struct {
	Date      string
	Hour      int // -1 表示整天
	RequestID string
	UserID    int64
	Keyword   string
	Limit     int
	Refused   bool // 检索「官方拒答」留存
}

// RequestContentService 把网关请求内容按小时写入数据目录，异步、不阻塞请求：
// 队列满时直接丢弃；空闲时把已结束的小时压缩为 zstd；超出配额从最早的一天开始删除。
type RequestContentService struct {
	settingRepo SettingRepository
	dir         string
	now         func() time.Time
	idle        func() bool

	queue     chan *RequestContentRecord
	written   atomic.Int64
	dropped   atomic.Int64
	cfg       atomic.Pointer[requestContentRuntime]
	refreshMu sync.Mutex
	fileMu    sync.Mutex // 维护任务与检索之间互斥文件替换

	refused *RequestContentService // 官方拒答请求的独立留存，目录与配额都分开
}

type requestContentRuntime struct {
	cfg      RequestContentConfig
	loadedAt time.Time
}

func NewRequestContentService(settingRepo SettingRepository, contentModeration *ContentModerationService) *RequestContentService {
	dir := filepath.Join(requestContentDataDir(), requestContentDirName)
	svc := newRequestContentService(settingRepo, dir)
	go svc.writeLoop()
	go svc.refused.writeLoop()
	go svc.maintainLoop()
	if contentModeration != nil {
		contentModeration.requestContent.Store(svc)
	}
	return svc
}

func newRequestContentService(settingRepo SettingRepository, dir string) *RequestContentService {
	svc := newRequestContentStore(settingRepo, dir)
	svc.refused = newRequestContentStore(settingRepo, filepath.Join(filepath.Dir(dir), requestContentRefusedDirName))
	return svc
}

func newRequestContentStore(settingRepo SettingRepository, dir string) *RequestContentService {
	return &RequestContentService{
		settingRepo: settingRepo,
		dir:         dir,
		now:         time.Now,
		idle:        systemIdle,
		queue:       make(chan *RequestContentRecord, requestContentQueueSize),
	}
}

// RequestContent 返回请求内容留存服务；未注入时为 nil。
func (s *ContentModerationService) RequestContent() *RequestContentService {
	if s == nil {
		return nil
	}
	return s.requestContent.Load()
}

func requestContentDataDir() string {
	if dir := strings.TrimSpace(os.Getenv("DATA_DIR")); dir != "" {
		return dir
	}
	if info, err := os.Stat("/app/data"); err == nil && info.IsDir() {
		return "/app/data"
	}
	return "data"
}

// ---------- 配置 ----------

func (s *RequestContentService) config(ctx context.Context) RequestContentConfig {
	if rt := s.cfg.Load(); rt != nil && s.now().Sub(rt.loadedAt) < requestContentConfigTTL {
		return rt.cfg
	}
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	if rt := s.cfg.Load(); rt != nil && s.now().Sub(rt.loadedAt) < requestContentConfigTTL {
		return rt.cfg
	}
	cfg := DefaultRequestContentConfig()
	if s.settingRepo != nil {
		values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyRequestContentConfig})
		if err != nil {
			if rt := s.cfg.Load(); rt != nil {
				return rt.cfg // 读取失败沿用上一份
			}
		} else if raw := strings.TrimSpace(values[SettingKeyRequestContentConfig]); raw != "" {
			if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
				slog.Warn("request_content.config_invalid", "error", err)
				cfg = DefaultRequestContentConfig()
			}
		}
	}
	cfg.normalize()
	s.cfg.Store(&requestContentRuntime{cfg: cfg, loadedAt: s.now()})
	return cfg
}

func (s *RequestContentService) UpdateConfig(ctx context.Context, cfg RequestContentConfig) (RequestContentConfig, error) {
	cfg.normalize()
	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, err
	}
	if err := s.settingRepo.Set(ctx, SettingKeyRequestContentConfig, string(raw)); err != nil {
		return cfg, err
	}
	s.cfg.Store(nil)
	return s.config(ctx), nil
}

// ---------- 采集（网关热路径） ----------

// Capture 复制请求体并非阻塞入队；队列满则丢弃，绝不阻塞请求。
func (s *RequestContentService) Capture(ctx context.Context, rec RequestContentRecord, body []byte) {
	if s == nil || len(body) == 0 || !s.config(ctx).Enabled {
		return
	}
	s.enqueue(rec, body, requestContentMaxBody)
}

func (s *RequestContentService) enqueue(rec RequestContentRecord, body []byte, maxBody int) {
	rec.Time = s.now()
	rec.BodyBytes = len(body)
	if len(body) > maxBody {
		body = body[:maxBody]
		rec.Truncated = true
	}
	rec.Body = string(body) // string() 会复制，后续请求体被改写也不影响
	select {
	case s.queue <- &rec:
	default:
		s.dropped.Add(1)
	}
}

// requestContentPending 是当前请求的留存信息；body 只引用原请求体，确认被官方拒答时才复制。
type requestContentPending struct {
	svc  *RequestContentService
	rec  RequestContentRecord
	body []byte
}

const requestContentPendingCtxKey = "request_content_pending"

// Track 在请求上下文中登记留存信息，供上游拒答时单独保存。
func (s *RequestContentService) Track(c *gin.Context, rec RequestContentRecord, body []byte) {
	if s == nil || c == nil || len(body) == 0 {
		return
	}
	c.Set(requestContentPendingCtxKey, &requestContentPending{svc: s, rec: rec, body: body})
}

// archiveRefusedRequest 单独保存被官方拒答的请求，每个请求只保存一次；不依赖防蒸馏开关与普通留存开关。
func archiveRefusedRequest(c *gin.Context, status int, category, message string) {
	if c == nil {
		return
	}
	v, _ := c.Get(requestContentPendingCtxKey)
	p, ok := v.(*requestContentPending)
	if !ok || p == nil || p.svc == nil || p.svc.refused == nil {
		return
	}
	c.Set(requestContentPendingCtxKey, (*requestContentPending)(nil))
	ctx := context.Background()
	if c.Request != nil {
		ctx = c.Request.Context()
	}
	if !p.svc.config(ctx).RefusedEnabled {
		return
	}
	rec := p.rec
	rec.RefusalStatus, rec.RefusalCategory = status, strings.TrimSpace(category)
	rec.RefusalMessage = trimAntiDistillRunes(strings.TrimSpace(message), 1000)
	p.svc.refused.enqueue(rec, p.body, requestContentRefusedMaxBody)
}

// ---------- 写入 ----------

func (s *RequestContentService) hourPath(t time.Time) string {
	return filepath.Join(s.dir, t.Format("2006-01-02"), fmt.Sprintf("%02d.jsonl", t.Hour()))
}

func (s *RequestContentService) writeLoop() {
	var (
		file    *os.File
		buf     *bufio.Writer
		curPath string
		dirty   bool
	)
	closeFile := func() {
		if file == nil {
			return
		}
		_ = buf.Flush()
		_ = file.Close()
		file, buf, curPath, dirty = nil, nil, "", false
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case rec := <-s.queue:
			path := s.hourPath(s.now())
			if path != curPath {
				closeFile()
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					slog.Warn("request_content.mkdir_failed", "error", err)
					s.dropped.Add(1)
					continue
				}
				f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
				if err != nil {
					slog.Warn("request_content.open_failed", "error", err)
					s.dropped.Add(1)
					continue
				}
				file, buf, curPath = f, bufio.NewWriterSize(f, 256<<10), path
			}
			line, err := json.Marshal(rec)
			if err != nil {
				s.dropped.Add(1)
				continue
			}
			_, _ = buf.Write(line)
			_ = buf.WriteByte('\n')
			dirty = true
			s.written.Add(1)
		case <-tick.C:
			if file != nil && s.hourPath(s.now()) != curPath {
				closeFile() // 跨小时后关闭旧文件，便于压缩
			} else if dirty {
				_ = buf.Flush()
				dirty = false
			}
		}
	}
}

// ---------- 维护：压缩 + 配额 ----------

func (s *RequestContentService) maintainLoop() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for range tick.C {
		s.maintain(context.Background())
	}
}

func (s *RequestContentService) maintain(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("request_content.maintain_panic", "panic", r)
		}
	}()
	s.compressClosedHours()
	cfg := s.config(ctx)
	s.enforceQuota(cfg.quotaBytes())
	if r := s.refused; r != nil {
		r.compressClosedHours()
		r.enforceMaxAge(cfg.RefusedDays)
		r.enforceQuota(cfg.refusedQuotaBytes())
	}
}

// enforceMaxAge 删除超过保留天数的整天目录。
func (s *RequestContentService) enforceMaxAge(maxDays int) {
	if maxDays <= 0 {
		return
	}
	oldest := s.now().AddDate(0, 0, -maxDays).Format("2006-01-02")
	days, _ := s.scanDays()
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	for _, d := range days {
		if d.Date >= oldest {
			return
		}
		if err := os.RemoveAll(filepath.Join(s.dir, d.Date)); err != nil {
			slog.Warn("request_content.remove_day_failed", "date", d.Date, "error", err)
			return
		}
	}
}

// compressClosedHours 只压缩已结束且已静置的小时文件；系统不空闲时跳过（超过 24 小时的强制压缩）。
func (s *RequestContentService) compressClosedHours() {
	files, _ := filepath.Glob(filepath.Join(s.dir, "*", "*.jsonl"))
	sort.Strings(files)
	current := s.hourPath(s.now())
	for _, path := range files {
		if path == current {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || s.now().Sub(info.ModTime()) < requestContentSettleDelay {
			continue
		}
		if s.now().Sub(info.ModTime()) < requestContentForceCompress && (len(s.queue) > 16 || !s.idle()) {
			return
		}
		if err := s.compressFile(path); err != nil {
			slog.Warn("request_content.compress_failed", "path", path, "error", err)
			return
		}
	}
}

func (s *RequestContentService) compressFile(path string) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := path + ".zst.tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	enc, err := zstd.NewWriter(out, zstd.WithEncoderLevel(zstd.SpeedBetterCompression), zstd.WithEncoderConcurrency(1))
	if err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if _, err := io.Copy(enc, in); err != nil {
		_ = enc.Close()
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := enc.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	if err := os.Rename(tmp, path+".zst"); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Remove(path)
}

// enforceQuota 超出配额时从最早的一天整天删除；只剩今天时按小时删除最早的文件（当前小时保留）。
func (s *RequestContentService) enforceQuota(quota int64) {
	days, total := s.scanDays()
	if quota <= 0 || total <= quota {
		return
	}
	today := s.now().Format("2006-01-02")
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	for _, d := range days {
		if total <= quota {
			return
		}
		if d.Date == today {
			break
		}
		if err := os.RemoveAll(filepath.Join(s.dir, d.Date)); err != nil {
			slog.Warn("request_content.remove_day_failed", "date", d.Date, "error", err)
			return
		}
		slog.Info("request_content.quota_removed_day", "date", d.Date, "bytes", d.Bytes)
		total -= d.Bytes
	}
	current := s.hourPath(s.now())
	files, _ := filepath.Glob(filepath.Join(s.dir, today, "*"))
	sort.Strings(files)
	for _, f := range files {
		if total <= quota {
			return
		}
		if f == current || strings.HasSuffix(f, ".tmp") {
			continue
		}
		if info, err := os.Stat(f); err == nil && os.Remove(f) == nil {
			total -= info.Size()
		}
	}
}

// scanDays 按日期升序返回每天的占用。
func (s *RequestContentService) scanDays() ([]RequestContentDay, int64) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, 0
	}
	var days []RequestContentDay
	var total int64
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := time.Parse("2006-01-02", e.Name()); err != nil {
			continue
		}
		day := RequestContentDay{Date: e.Name()}
		files, _ := os.ReadDir(filepath.Join(s.dir, e.Name()))
		for _, f := range files {
			info, err := f.Info()
			if err != nil || f.IsDir() {
				continue
			}
			day.Bytes += info.Size()
			day.Files++
			if strings.HasSuffix(f.Name(), ".jsonl") {
				day.Uncompressed++
			}
		}
		total += day.Bytes
		days = append(days, day)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	return days, total
}

// systemIdle 以 1 分钟负载低于 CPU 核数的一半视为空闲；读不到负载（非 Linux）时视为空闲。
func systemIdle() bool {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return true
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return true
	}
	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return true
	}
	return load < float64(runtime.NumCPU())*0.5
}

// ---------- 管理端：状态 / 检索 ----------

func (s *RequestContentService) Status(ctx context.Context) RequestContentStatus {
	cfg := s.config(ctx)
	days, total := s.scanDays()
	for i, j := 0, len(days)-1; i < j; i, j = i+1, j-1 {
		days[i], days[j] = days[j], days[i] // 最近的在前
	}
	var refusedDays []RequestContentDay
	var refusedBytes, refusedDropped int64
	if s.refused != nil {
		refusedDays, refusedBytes = s.refused.scanDays()
		slices.Reverse(refusedDays)
		refusedDropped = s.refused.dropped.Load()
	}
	return RequestContentStatus{
		RefusedUsedBytes: refusedBytes, RefusedQuotaBytes: cfg.refusedQuotaBytes(), RefusedDays: refusedDays, RefusedDropped: refusedDropped,
		Config: cfg, Dir: s.dir, UsedBytes: total, QuotaBytes: cfg.quotaBytes(), Days: days,
		Written: s.written.Load(), Dropped: s.dropped.Load(), Queued: len(s.queue),
	}
}

var ErrRequestContentBadQuery = errors.New("invalid request content query")

// Search 扫描指定日期（可选小时）的文件，返回最近的匹配项（不含完整请求体）。
func (s *RequestContentService) Search(q RequestContentQuery) ([]RequestContentRecord, error) {
	limit := q.Limit
	if limit <= 0 || limit > requestContentSearchLimit {
		limit = 50
	}
	out := make([]RequestContentRecord, 0, limit)
	err := s.scan(q, func(rec RequestContentRecord) bool {
		rec.Excerpt = requestContentExcerpt(rec.Protocol, rec.Body)
		rec.Body = ""
		if len(out) == limit {
			out = out[1:]
		}
		out = append(out, rec)
		return true
	})
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, err
}

// Get 返回指定请求号的完整记录。
func (s *RequestContentService) Get(q RequestContentQuery) (*RequestContentRecord, error) {
	if strings.TrimSpace(q.RequestID) == "" {
		return nil, ErrRequestContentBadQuery
	}
	var found *RequestContentRecord
	err := s.scan(q, func(rec RequestContentRecord) bool {
		found = &rec
		return false
	})
	return found, err
}

func (s *RequestContentService) scan(q RequestContentQuery, fn func(RequestContentRecord) bool) error {
	if q.Refused && s.refused != nil {
		q.Refused = false
		return s.refused.scan(q, fn)
	}
	if _, err := time.Parse("2006-01-02", q.Date); err != nil || q.Hour < -1 || q.Hour > 23 {
		return ErrRequestContentBadQuery
	}
	var paths []string
	for h := 0; h < 24; h++ {
		if q.Hour >= 0 && h != q.Hour {
			continue
		}
		base := filepath.Join(s.dir, q.Date, fmt.Sprintf("%02d.jsonl", h))
		paths = append(paths, base+".zst", base)
	}
	reqID := strings.TrimSpace(q.RequestID)
	keyword := strings.TrimSpace(q.Keyword)
	for _, p := range paths {
		cont, err := s.scanFile(p, func(line []byte) bool {
			if reqID != "" && !strings.Contains(string(line), reqID) {
				return true
			}
			if keyword != "" && !strings.Contains(string(line), keyword) {
				return true
			}
			var rec RequestContentRecord
			if json.Unmarshal(line, &rec) != nil {
				return true
			}
			if reqID != "" && rec.RequestID != reqID {
				return true
			}
			if q.UserID > 0 && rec.UserID != q.UserID {
				return true
			}
			return fn(rec)
		})
		if err != nil {
			return err
		}
		if !cont {
			return nil
		}
	}
	return nil
}

func (s *RequestContentService) scanFile(path string, fn func([]byte) bool) (bool, error) {
	s.fileMu.Lock()
	f, err := os.Open(path)
	s.fileMu.Unlock()
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, err
	}
	defer func() { _ = f.Close() }()
	var r io.Reader = f
	if strings.HasSuffix(path, ".zst") {
		dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return false, err
		}
		defer dec.Close()
		r = dec
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8*requestContentRefusedMaxBody)
	for sc.Scan() {
		if !fn(sc.Bytes()) {
			return false, nil
		}
	}
	return true, sc.Err()
}

// requestContentExcerpt 优先取最后一条用户消息作为摘要，解析不到时退回原始请求体开头。
func requestContentExcerpt(protocol, body string) string {
	text := body
	if _, lastUser := ExtractAntiDistillPromptText(protocol, []byte(body)); strings.TrimSpace(lastUser) != "" {
		text = lastUser
	}
	r := []rune(text)
	if len(r) > requestContentExcerptRunes {
		return string(r[:requestContentExcerptRunes]) + "…"
	}
	return text
}
