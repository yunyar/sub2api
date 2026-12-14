package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newRequestContentTestService(t *testing.T, values map[string]string) (*RequestContentService, *time.Time) {
	t.Helper()
	settings := &contentModerationTestSettingRepo{values: values}
	svc := newRequestContentService(settings, t.TempDir())
	clock := time.Date(2026, 12, 14, 13, 30, 0, 0, time.Local)
	svc.now = func() time.Time { return clock }
	svc.idle = func() bool { return true }
	return svc, &clock
}

func writeRequestContentFile(t *testing.T, path string, size int, mtime time.Time) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o640))
	require.NoError(t, os.Chtimes(path, mtime, mtime))
}

func TestRequestContentCaptureWriteSearchGet(t *testing.T) {
	svc, _ := newRequestContentTestService(t, map[string]string{})
	go svc.writeLoop()
	ctx := context.Background()
	body := `{"model":"claude-opus-5-5","messages":[{"role":"user","content":"帮我写一个排序函数"}]}`
	svc.Capture(ctx, RequestContentRecord{RequestID: "req-a", UserID: 7, Protocol: ContentModerationProtocolAnthropicMessages}, []byte(body))
	svc.Capture(ctx, RequestContentRecord{RequestID: "req-b", UserID: 8}, []byte(`{"messages":[]}`))
	big := make([]byte, requestContentMaxBody+10)
	svc.Capture(ctx, RequestContentRecord{RequestID: "req-big", UserID: 7}, big)

	path := svc.hourPath(svc.now())
	require.Eventually(t, func() bool {
		raw, err := os.ReadFile(path)
		return err == nil && strings.Count(string(raw), "\n") == 3
	}, 5*time.Second, 50*time.Millisecond)

	items, err := svc.Search(RequestContentQuery{Date: "2026-12-14", Hour: 13, UserID: 7})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "req-big", items[0].RequestID, "最近的在前")
	require.Empty(t, items[1].Body, "检索结果不带完整请求体")
	require.Equal(t, "帮我写一个排序函数", items[1].Excerpt, "摘要取最后一条用户消息")

	rec, err := svc.Get(RequestContentQuery{Date: "2026-12-14", Hour: -1, RequestID: "req-a"})
	require.NoError(t, err)
	require.NotNil(t, rec)
	require.Equal(t, body, rec.Body)

	rec, err = svc.Get(RequestContentQuery{Date: "2026-12-14", Hour: 13, RequestID: "req-big"})
	require.NoError(t, err)
	require.True(t, rec.Truncated)
	require.Equal(t, requestContentMaxBody+10, rec.BodyBytes)
	require.Len(t, rec.Body, requestContentMaxBody)

	_, err = svc.Search(RequestContentQuery{Date: "bad", Hour: -1})
	require.ErrorIs(t, err, ErrRequestContentBadQuery)
}

func TestRequestContentDisabledAndQueueFull(t *testing.T) {
	svc, _ := newRequestContentTestService(t, map[string]string{SettingKeyRequestContentConfig: `{"enabled":false,"quota_gb":10}`})
	svc.Capture(context.Background(), RequestContentRecord{RequestID: "x"}, []byte("{}"))
	require.Zero(t, len(svc.queue), "关闭时不采集")

	svc2, _ := newRequestContentTestService(t, map[string]string{})
	svc2.queue = make(chan *RequestContentRecord, 1)
	svc2.Capture(context.Background(), RequestContentRecord{RequestID: "1"}, []byte("{}"))
	svc2.Capture(context.Background(), RequestContentRecord{RequestID: "2"}, []byte("{}"))
	require.Equal(t, int64(1), svc2.dropped.Load(), "队列满直接丢弃，不阻塞请求")
}

func TestRequestContentCompressOnlyWhenIdleOrStale(t *testing.T) {
	svc, clock := newRequestContentTestService(t, map[string]string{})
	line := `{"t":"2026-12-14T11:00:00+08:00","request_id":"old-1","user_id":3,"body_bytes":2,"body":"{}"}` + "\n"
	old := filepath.Join(svc.dir, "2026-12-14", "11.jsonl")
	require.NoError(t, os.MkdirAll(filepath.Dir(old), 0o750))
	require.NoError(t, os.WriteFile(old, []byte(line), 0o640))
	require.NoError(t, os.Chtimes(old, clock.Add(-10*time.Minute), clock.Add(-10*time.Minute)))
	current := svc.hourPath(*clock)
	writeRequestContentFile(t, current, 10, clock.Add(-10*time.Minute))

	svc.idle = func() bool { return false }
	svc.compressClosedHours()
	require.FileExists(t, old, "繁忙时不压缩")

	svc.idle = func() bool { return true }
	svc.compressClosedHours()
	require.NoFileExists(t, old)
	require.FileExists(t, old+".zst")
	require.FileExists(t, current, "当前小时不压缩")

	rec, err := svc.Get(RequestContentQuery{Date: "2026-12-14", Hour: 11, RequestID: "old-1"})
	require.NoError(t, err)
	require.NotNil(t, rec, "压缩后仍可检索")

	stale := filepath.Join(svc.dir, "2026-12-12", "05.jsonl")
	writeRequestContentFile(t, stale, 10, clock.Add(-30*time.Hour))
	svc.idle = func() bool { return false }
	svc.compressClosedHours()
	require.FileExists(t, stale+".zst", "超过 24 小时即使繁忙也压缩")
}

func TestRequestContentQuotaRemovesOldestDaysFirst(t *testing.T) {
	svc, clock := newRequestContentTestService(t, map[string]string{})
	old := clock.Add(-time.Hour)
	writeRequestContentFile(t, filepath.Join(svc.dir, "2026-12-11", "00.jsonl.zst"), 400, old)
	writeRequestContentFile(t, filepath.Join(svc.dir, "2026-12-12", "00.jsonl.zst"), 400, old)
	writeRequestContentFile(t, filepath.Join(svc.dir, "2026-12-13", "00.jsonl.zst"), 400, old)
	writeRequestContentFile(t, filepath.Join(svc.dir, "2026-12-14", "09.jsonl.zst"), 300, old)
	writeRequestContentFile(t, svc.hourPath(*clock), 300, old)

	svc.enforceQuota(1200)
	require.NoDirExists(t, filepath.Join(svc.dir, "2026-12-11"))
	require.NoDirExists(t, filepath.Join(svc.dir, "2026-12-12"))
	require.DirExists(t, filepath.Join(svc.dir, "2026-12-13"))

	svc.enforceQuota(500)
	require.NoDirExists(t, filepath.Join(svc.dir, "2026-12-13"))
	require.NoFileExists(t, filepath.Join(svc.dir, "2026-12-14", "09.jsonl.zst"), "只剩今天时按小时删除")
	require.FileExists(t, svc.hourPath(*clock), "当前小时保留")

	status := svc.Status(context.Background())
	require.Equal(t, int64(300), status.UsedBytes)
	require.Equal(t, int64(10)<<30, status.QuotaBytes)
}

func TestRequestContentConfigNormalize(t *testing.T) {
	svc, _ := newRequestContentTestService(t, map[string]string{})
	cfg, err := svc.UpdateConfig(context.Background(), RequestContentConfig{Enabled: true, QuotaGB: -1})
	require.NoError(t, err)
	require.Equal(t, float64(10), cfg.QuotaGB)
	require.True(t, svc.config(context.Background()).Enabled)
}
