package chat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func randomID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

var validSession = regexp.MustCompile(`^ses_[a-zA-Z0-9_-]{8,96}$`)

func conversation(h http.Header) string {
	var identity string
	for _, key := range []string{"X-Opencode-Session-Id", "X-Opencode-Session"} {
		values := h.Values(key)
		if len(values) == 0 {
			continue
		}
		if len(values) != 1 || !validSession.MatchString(values[0]) || identity != "" && identity != values[0] {
			return ""
		}
		identity = values[0]
	}
	return identity
}

func bodyEnd(ids, suffix []int) int {
	n := len(ids) - len(suffix)
	if n > 0 && len(suffix) != 0 && slices.Equal(ids[n:], suffix) {
		return n
	}
	return 0
}
func compare(prev, ids []int, before, end int) (lcp, one, two int) {
	if before == 0 || end == 0 {
		return
	}
	for lcp < min(len(ids), len(prev)) && prev[lcp] == ids[lcp] {
		lcp++
	}
	point, target := (before-1)/16*16, (end-1)/16*16
	if point > 16 && point <= min(lcp, target) {
		one = point
	}
	bound := target
	if target > 32 && target-16 != point && target != point {
		bound -= 16
	}
	for _, p := range []int{point, point - 16} {
		if p > 16 && p <= min(lcp, bound) {
			two = p
			break
		}
	}
	return
}

// Private to one OpenCode process. Only the foreground owner or its idle
// job can access it. The next owner joins that job before calling begin.
type tracker struct {
	slots, previousEnd          int
	idle                        idleStats
	guide                       bool
	suffix, previous, generated []int
	identity, scope, path       string
	clear                       func() error
	stats                       map[string]any
}

func newTracker(home string, automatic, fast bool, v *q4.Vocab, board *q4.Board) (*tracker, error) {
	mode, explicit := os.LookupEnv("NUC_SESSION_CACHE")
	if !explicit {
		if !automatic {
			return nil, nil
		}
		mode = "2"
	}
	t := &tracker{guide: fast, clear: func() error { return board.Clear(context.Background(), true) }}
	switch mode {
	case "0":
		return nil, nil
	case "shadow":
	case "1":
		t.slots = 1
	case "2":
		t.slots = 2
	default:
		return nil, errors.New("NUC_SESSION_CACHE: 0, shadow, 1, 2")
	}
	if explicit {
		t.path = filepath.Join(home, "session-stats.jsonl")
	}
	var err error
	t.suffix, err = v.Suffix()
	return t, err
}

func (t *tracker) reset() error {
	active := t.scope != "" && t.slots > 0
	t.identity, t.scope = "", ""
	t.previous, t.generated = nil, nil
	t.previousEnd, t.idle = 0, idleStats{}
	if active {
		return t.clear()
	}
	return nil
}
func (t *tracker) discard() {
	if err := t.reset(); err != nil {
		fmt.Fprintln(os.Stderr, "NUCの会話キャッシュを解放できませんでした。次回は新しい識別子を使います。")
	}
}
func (t *tracker) begin(h http.Header, ids []int) (*q4.Reservation, error) {
	end := bodyEnd(ids, t.suffix)
	var identity string
	if end > 32 || end > 0 && t.path != "" {
		identity = conversation(h)
	}
	prior := t.idle
	if identity != t.identity {
		prior = idleStats{}
	}
	if identity != t.identity || prior.failed {
		if err := t.reset(); err != nil {
			return nil, err
		}
		if identity != "" {
			t.identity = identity
			t.scope = randomID(16)
		}
	}
	lcp, one, two := compare(t.previous, ids, t.previousEnd, end)
	t.stats = map[string]any{
		"inputs": len(ids), "previous": len(t.previous), "body_end": end, "lcp": lcp, "one": one, "two": two,
		"generation_match": len(t.previous) > 0 && len(t.generated) <= len(ids) && slices.Equal(t.generated, ids[:len(t.generated)]),
	}
	if prior.scheduled {
		t.stats["idle_steps"], t.stats["idle_s"] = prior.steps, prior.elapsed.Seconds()
		t.stats["idle_interrupted"], t.stats["idle_failed"] = prior.interrupted, prior.failed
	}
	t.idle = idleStats{}
	if t.scope != "" && t.slots > 0 {
		return &q4.Reservation{Scope: t.scope, End: end, Slots: t.slots, Guide: t.guide && q4.PublicGuide(ids, end)}, nil
	}
	return nil, nil
}
func (t *tracker) accept(ids []int, r *q4.Result) error {
	s := t.stats
	s["outputs"], s["slots"], s["skipped"] = len(r.Tokens), t.slots, r.Prefix.Skipped
	if len(r.Draft) == 4 {
		s["draft_proposed"], s["draft_accepted"] = r.Draft[2], r.Draft[3]
	}
	if rec := r.Receipt; rec != nil {
		allowed := s["two"].(int)
		if t.slots == 1 {
			allowed = s["one"].(int)
		}
		if rec.Reason == "guide" {
			if !t.guide || !q4.PublicGuide(ids, bodyEnd(ids, t.suffix)) || rec.Skipped != q4.GuidePos {
				return errors.New("unexpected public prefix")
			}
			allowed = q4.GuidePos
		}
		if t.scope == "" || t.slots == 0 || rec.Skipped != 0 && rec.Skipped != allowed {
			return errors.New("unexpected session restore")
		}
		s["guest_lcp"], s["skipped"], s["reason"], s["bytes"] = rec.LCP, rec.Skipped, rec.Reason, rec.Bytes
	}
	if t.identity != "" {
		t.previous, t.previousEnd = ids, bodyEnd(ids, t.suffix)
		t.generated = slices.Clone(ids)
		for i := 0; i+1 < len(r.Tokens); i++ {
			t.generated = append(t.generated, r.Tokens[i].ID)
		}
	}
	return nil
}

type timings struct{ received, encoded, ready, displayed time.Time }

func (t *tracker) log(r *q4.Result, clock timings) {
	if t.path == "" || len(r.Times) == 0 {
		return
	}
	s := t.stats
	s["encode_s"] = clock.encoded.Sub(clock.received).Seconds()
	s["wait_s"] = clock.ready.Sub(clock.encoded).Seconds()
	s["setup_s"] = r.Started.Sub(clock.ready).Seconds()
	s["first_s"], s["last_s"] = r.Times[0], r.Times[len(r.Times)-1]
	s["done_s"] = r.Done.Sub(r.Started).Seconds()
	s["first_http_s"] = nil
	if !clock.displayed.IsZero() {
		s["first_http_s"] = clock.displayed.Sub(clock.received).Seconds()
	}
	s["http_s"] = time.Since(clock.received).Seconds()
	// No identifiers, prompts, model output, keys, or raw wire data.
	f, err := os.OpenFile(t.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err == nil {
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			err = errors.New("not a private file")
		} else {
			err = json.NewEncoder(f).Encode(s)
		}
		if e = f.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "NUCの会話統計を保存できませんでした。")
	}
}
