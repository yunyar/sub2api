package service

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"hash/fnv"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// 上游拒答近似重发识别（借鉴 vm2api refusal-similarity）：
//   - 长提问（≥ antiDistillSimilarLongRunes）用 128 槽 MinHash（5 字符 shingle）估计 Jaccard，≥ 0.9 视为同一提问；
//   - 短提问用字符二元组 Dice 系数，≥ 0.8 视为同一提问；太短（< antiDistillSimilarMinRunes）不比较。
const (
	antiDistillSimilarMaxRunes   = 8000
	antiDistillSimilarLongRunes  = 512
	antiDistillSimilarMinRunes   = 24
	antiDistillSimilarSlots      = 128
	antiDistillSimilarShingle    = 5
	antiDistillSimilarJaccard    = 0.9
	antiDistillSimilarDice       = 0.8
	antiDistillSimilarCacheTTL   = time.Minute
	antiDistillSimilarStoreLimit = 5000
)

// AntiDistillRefusalStore 保存上游拒答过的提问签名（Redis 实现，可选能力）。
// 成员格式为 "<提问指纹>|<签名>"，删除指纹时可一并删除签名。
type AntiDistillRefusalStore interface {
	AddRefusalSignature(ctx context.Context, member string, ttl time.Duration) error
	ListRefusalSignatures(ctx context.Context) ([]string, error)
	RemoveRefusalSignatures(ctx context.Context, fingerprint string) (bool, error)
}

type antiDistillSignature struct {
	minhash []uint32 // 长提问
	grams   []uint32 // 短提问：排序去重后的二元组哈希
	runes   int
	source  string // 学习到该签名的提问指纹
}

type antiDistillRefusalSigCache struct {
	loadedAt time.Time
	sigs     []antiDistillSignature
}

func normalizeAntiDistillSimilarText(text string) []rune {
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	r := []rune(text)
	if len(r) > antiDistillSimilarMaxRunes {
		r = r[:antiDistillSimilarMaxRunes]
	}
	return r
}

func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func antiDistillRuneHash(r []rune) uint64 {
	h := fnv.New64a()
	var buf [utf8.UTFMax]byte
	for _, c := range r {
		n := utf8.EncodeRune(buf[:], c)
		_, _ = h.Write(buf[:n])
	}
	return h.Sum64()
}

// computeAntiDistillSignature 返回提问签名；太短时 ok=false。
func computeAntiDistillSignature(text string) (antiDistillSignature, bool) {
	r := normalizeAntiDistillSimilarText(text)
	sig := antiDistillSignature{runes: len(r)}
	if len(r) < antiDistillSimilarMinRunes {
		return sig, false
	}
	if len(r) >= antiDistillSimilarLongRunes {
		mins := make([]uint32, antiDistillSimilarSlots)
		for i := range mins {
			mins[i] = ^uint32(0)
		}
		for i := 0; i+antiDistillSimilarShingle <= len(r); i++ {
			h := antiDistillRuneHash(r[i : i+antiDistillSimilarShingle])
			for k := range mins {
				v := uint32(splitmix64(h ^ uint64(k)*0x9e3779b97f4a7c15))
				if v < mins[k] {
					mins[k] = v
				}
			}
		}
		sig.minhash = mins
		return sig, true
	}
	set := make(map[uint32]struct{}, len(r))
	for i := 0; i+2 <= len(r); i++ {
		set[uint32(antiDistillRuneHash(r[i:i+2]))] = struct{}{}
	}
	grams := make([]uint32, 0, len(set))
	for g := range set {
		grams = append(grams, g)
	}
	sort.Slice(grams, func(i, j int) bool { return grams[i] < grams[j] })
	sig.grams = grams
	return sig, true
}

// antiDistillSignatureSimilarity 返回两个签名的相似度与对应阈值；类型不同返回 0。
func antiDistillSignatureSimilarity(a, b antiDistillSignature) (float64, float64) {
	switch {
	case a.minhash != nil && b.minhash != nil:
		eq := 0
		for i := range a.minhash {
			if a.minhash[i] == b.minhash[i] {
				eq++
			}
		}
		return float64(eq) / float64(len(a.minhash)), antiDistillSimilarJaccard
	case a.grams != nil && b.grams != nil:
		la, lb := len(a.grams), len(b.grams)
		if la == 0 || lb == 0 {
			return 0, antiDistillSimilarDice
		}
		lo := min(la, lb)
		if float64(2*lo)/float64(la+lb) < antiDistillSimilarDice {
			return 0, antiDistillSimilarDice // 长度差太多，不可能达到阈值
		}
		inter := 0
		for i, j := 0, 0; i < la && j < lb; {
			switch {
			case a.grams[i] == b.grams[j]:
				inter++
				i++
				j++
			case a.grams[i] < b.grams[j]:
				i++
			default:
				j++
			}
		}
		return float64(2*inter) / float64(la+lb), antiDistillSimilarDice
	}
	return 0, 1
}

func encodeAntiDistillSignature(sig antiDistillSignature) string {
	list, kind := sig.minhash, "m:"
	if list == nil {
		list, kind = sig.grams, "g:"
	}
	buf := make([]byte, 4*len(list))
	for i, v := range list {
		binary.BigEndian.PutUint32(buf[4*i:], v)
	}
	return kind + hex.EncodeToString(buf)
}

func decodeAntiDistillSignature(raw string) (antiDistillSignature, bool) {
	if len(raw) < 2 {
		return antiDistillSignature{}, false
	}
	buf, err := hex.DecodeString(raw[2:])
	if err != nil || len(buf)%4 != 0 {
		return antiDistillSignature{}, false
	}
	list := make([]uint32, len(buf)/4)
	for i := range list {
		list[i] = binary.BigEndian.Uint32(buf[4*i:])
	}
	switch raw[:2] {
	case "m:":
		if len(list) != antiDistillSimilarSlots {
			return antiDistillSignature{}, false
		}
		return antiDistillSignature{minhash: list}, true
	case "g:":
		return antiDistillSignature{grams: list}, true
	}
	return antiDistillSignature{}, false
}

func (s *AntiDistillService) refusalStore() AntiDistillRefusalStore {
	if s == nil || s.store == nil {
		return nil
	}
	rs, _ := s.store.(AntiDistillRefusalStore)
	return rs
}

// loadRefusalSignatures 返回缓存的拒答签名（每分钟最多读一次 Redis）。
func (s *AntiDistillService) loadRefusalSignatures(ctx context.Context) []antiDistillSignature {
	rs := s.refusalStore()
	if rs == nil {
		return nil
	}
	if c := s.refusalSigs.Load(); c != nil && s.now().Sub(c.loadedAt) < antiDistillSimilarCacheTTL {
		return c.sigs
	}
	raw, err := rs.ListRefusalSignatures(ctx)
	if err != nil {
		slog.Warn("anti_distill.list_refusal_signatures_failed", "error", err)
		return nil
	}
	sigs := make([]antiDistillSignature, 0, len(raw))
	for _, r := range raw {
		source := ""
		if i := strings.IndexByte(r, '|'); i >= 0 {
			source, r = r[:i], r[i+1:]
		}
		if sig, ok := decodeAntiDistillSignature(r); ok {
			sig.source = source
			sigs = append(sigs, sig)
		}
	}
	s.refusalSigs.Store(&antiDistillRefusalSigCache{loadedAt: s.now(), sigs: sigs})
	return sigs
}

// matchSimilarRefusal 判断提问是否是上游拒答过的提问的近似重发，并返回最相似提问的指纹。没有已存签名时不计算签名。
func (s *AntiDistillService) matchSimilarRefusal(ctx context.Context, text string) (float64, string, bool) {
	sigs := s.loadRefusalSignatures(ctx)
	if len(sigs) == 0 {
		return 0, "", false
	}
	own, ok := computeAntiDistillSignature(text)
	if !ok {
		return 0, "", false
	}
	best, source := 0.0, ""
	for _, sig := range sigs {
		if score, line := antiDistillSignatureSimilarity(own, sig); score >= line && score > best {
			best, source = score, sig.source
		}
	}
	return best, source, best > 0
}

// rememberRefusalSignature 记录上游拒答提问的签名，供之后近似匹配。
func (s *AntiDistillService) rememberRefusalSignature(ctx context.Context, fingerprint, text string, ttl time.Duration) {
	rs := s.refusalStore()
	if rs == nil {
		return
	}
	sig, ok := computeAntiDistillSignature(text)
	if !ok {
		return
	}
	if err := rs.AddRefusalSignature(ctx, fingerprint+"|"+encodeAntiDistillSignature(sig), ttl); err != nil {
		slog.Warn("anti_distill.add_refusal_signature_failed", "error", err)
		return
	}
	s.refusalSigs.Store(nil)
}
