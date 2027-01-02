package chat

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func TestIdleConfig(t *testing.T) {
	v, b := &q4.Vocab{}, &q4.Board{Persistent: true}
	tr := &tracker{slots: 2}
	t.Setenv("NUC_IDLE_PREFILL", "1")
	p, err := newIdlePrep(true, tr, v, b)
	if err != nil || p == nil || p.delay != time.Second {
		t.Fatal(p, err)
	}
	for _, item := range []struct {
		interactive bool
		t           *tracker
		b           *q4.Board
	}{
		{false, tr, b}, {true, nil, b}, {true, &tracker{}, b}, {true, tr, &q4.Board{}},
	} {
		if p, e := newIdlePrep(item.interactive, item.t, v, item.b); p != nil || e != nil {
			t.Fatal("ineligible", e)
		}
	}
	t.Setenv("NUC_IDLE_PREFILL", "0")
	if p, e := newIdlePrep(true, tr, v, b); p != nil || e != nil {
		t.Fatal("disabled", e)
	}
	t.Setenv("NUC_IDLE_PREFILL", "other")
	if _, e := newIdlePrep(true, tr, v, b); e == nil {
		t.Fatal("invalid option")
	}
}

func idleRequest() *http.Request {
	r := postReq("{" + userRequest + `,"stream":true,` + readWrite + "}")
	r.Header.Set("X-Opencode-Session-Id", "ses_1234abcd")
	return r
}

func idleIDs(n int) []int { return append(make([]int, n), 71, 72) }

func idleHandler(t *testing.T, answer string, skip int) *handler {
	t.Helper()
	h := fakeHandler(answer)
	h.track = &tracker{slots: 2, suffix: []int{71, 72}, clear: func() error { return nil }}
	n := 0
	h.encode = func(string, int) ([]int, error) {
		n++
		if n == 1 {
			return idleIDs(38), nil
		}
		return idleIDs(92), nil
	}
	generate := h.generate
	h.generate = func(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
		r, e := generate(ctx, req, emit)
		if req.Session != nil {
			rec := &q4.Receipt{Points: q4.Points(req.Session.End, req.Session.Slots), Reason: "cold"}
			if len(req.IDs) > 40 {
				r.EOG = false // Do not enqueue another job after the test's second turn.
				if skip > 0 {
					rec.Skipped, rec.Reason = skip, "hit"
				}
			}
			r.Receipt = rec
		}
		return r, e
	}
	h.idle = &idlePrep{
		encode: func(ctx context.Context, s string, limit int) ([]int, error) {
			if !strings.HasSuffix(s, "\nuser: 314\nassistant: "+answer) || limit != 1 {
				t.Error("unexpected replay")
			}
			return idleIDs(79), nil
		},
		advance: func(ctx context.Context, ids, prev []int, req q4.Reservation, rec *q4.Receipt) (*q4.Receipt, error) {
			pos := rec.Points[0]
			if req.Scope != h.track.scope || req.Slots != h.track.slots ||
				len(ids) != pos+17 || req.End != len(ids) || len(prev) <= pos || ids[len(ids)-1] != 0 {
				t.Error("invalid idle step")
			}
			return &q4.Receipt{Points: q4.Points(req.End, req.Slots), Skipped: pos, Reason: "hit"}, nil
		},
	}
	t.Cleanup(h.idle.shutdown)
	return h
}

func waitIdle(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("idle job stalled")
	}
}

func TestIdleReplaysDisplayedHistory(t *testing.T) {
	for _, slots := range []int{1, 2} {
		raw := tagOpen + "<function=missing>"
		h := idleHandler(t, unhandled+raw, 64)
		h.track.slots = slots
		generate := h.generate
		h.generate = func(ctx context.Context, r q4.Request, emit func(string)) (*q4.Result, error) {
			emit(raw)
			return generate(ctx, r, func(string) {})
		}
		text, _, _ := streamParts(t, serve(h, idleRequest()))
		if text != unhandled+raw {
			t.Fatal("wrong warning")
		}
		waitIdle(t, h.idle.done)
		if h.track.previousEnd != 65 || len(h.track.previous) != 65 || h.track.idle.steps != 2 {
			t.Fatal(h.track.idle)
		}
		w := serve(h, idleRequest())
		s := h.track.stats
		if w.Code != 200 || s["skipped"] != 64 || s["idle_steps"] != 2 || s["idle_interrupted"] != false || s["idle_failed"] != false {
			t.Fatal(s, w.Code)
		}
	}
}

func TestIdleForegroundPreempts(t *testing.T) {
	for _, tc := range []struct {
		phase       string
		skip, steps int
	}{
		{"delay", 32, 0}, {"encode", 32, 0}, {"drain", 48, 1}, {"preflight", 32, 0},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			h := idleHandler(t, "result", tc.skip)
			started := make(chan struct{})
			if tc.phase == "delay" {
				h.idle.delay = time.Hour
				close(started)
			}
			if tc.phase == "encode" {
				h.idle.encode = func(ctx context.Context, _ string, _ int) ([]int, error) {
					close(started)
					<-ctx.Done()
					return nil, ctx.Err()
				}
			}
			step := h.idle.advance
			h.idle.advance = func(ctx context.Context, ids, prev []int, s q4.Reservation, r *q4.Receipt) (*q4.Receipt, error) {
				if tc.phase != "drain" && tc.phase != "preflight" {
					t.Error("unwanted step")
					return nil, context.Canceled
				}
				close(started)
				<-ctx.Done()
				if tc.phase == "preflight" {
					return nil, ctx.Err()
				}
				return step(ctx, ids, prev, s, r)
			}
			serve(h, idleRequest())
			waitIdle(t, started)
			bad := idleRequest()
			bad.Header.Del("Authorization")
			if serve(h, bad).Code != 401 {
				t.Fatal("auth")
			}
			select {
			case <-h.idle.done:
				t.Fatal("unauthenticated interruption")
			default:
			}
			w := serve(h, idleRequest())
			s := h.track.stats
			if w.Code != 200 || s["skipped"] != tc.skip || s["idle_interrupted"] != true || s["idle_steps"] != tc.steps || s["idle_failed"] != false {
				t.Fatal(w.Code, s)
			}
		})
	}
}

func TestIdleSkip(t *testing.T) {
	for _, which := range []string{"tool", "queued", "incomplete", "no-session", "json", "missing-receipt", "disconnected"} {
		t.Run(which, func(t *testing.T) {
			answer := "done"
			if which == "tool" {
				answer = `{"name":"read","arguments":{"path":"a.go"}}`
			}
			h := idleHandler(t, answer, 0)
			req := idleRequest()
			if which == "json" {
				req = postReq("{" + userRequest + "}")
				req.Header.Set("X-Opencode-Session-Id", "ses_1234abcd")
			}
			if which == "no-session" {
				req.Header.Del("X-Opencode-Session-Id")
			}
			if which == "queued" {
				h.wait <- struct{}{}
			}
			ctx, cancel := context.WithCancel(req.Context())
			defer cancel()
			generate := h.generate
			h.generate = func(ctx context.Context, r q4.Request, emit func(string)) (*q4.Result, error) {
				result, e := generate(ctx, r, emit)
				switch which {
				case "missing-receipt":
					result.Receipt = nil
				case "incomplete":
					result.EOG = false
				case "disconnected":
					cancel()
				}
				return result, e
			}
			serve(h, req.WithContext(ctx))
			if h.idle.done != nil {
				t.Fatal("scheduled")
			}
		})
	}
}

func TestIdleErrorAndIsolation(t *testing.T) {
	for _, mode := range []string{"failed", "switched", "shutdown", "retokenized", "short", "bounds"} {
		t.Run(mode, func(t *testing.T) {
			h := idleHandler(t, "done", 0)
			clears := 0
			h.track.clear = func() error { clears++; return nil }
			if mode == "failed" {
				h.idle.advance = func(context.Context, []int, []int, q4.Reservation, *q4.Receipt) (*q4.Receipt, error) {
					return nil, errors.New("lost")
				}
			}
			if mode == "retokenized" || mode == "short" || mode == "bounds" {
				h.idle.encode = func(context.Context, string, int) ([]int, error) {
					if mode == "bounds" {
						return nil, q4.ErrBounds
					}
					if mode == "short" {
						return idleIDs(48), nil
					}
					ids := idleIDs(77)
					ids[31]++
					return ids, nil
				}
			}
			if mode == "shutdown" {
				h.idle.delay = time.Hour
			}
			serve(h, idleRequest())
			if mode == "shutdown" {
				h.idle.shutdown()
				waitIdle(t, h.idle.done)
				return
			}
			waitIdle(t, h.idle.done)
			before := h.track.scope
			req := idleRequest()
			if mode == "switched" {
				req.Header.Set("X-Opencode-Session-Id", "ses_8765abcd")
			}
			serve(h, req)
			change := mode == "switched" || mode == "failed"
			if change != (h.track.scope != before) || change != (clears == 1) || change != (h.track.stats["previous"] == 0) {
				t.Fatal(clears, h.track.stats)
			}
			if mode == "failed" && h.track.stats["idle_failed"] != true {
				t.Fatal("failure lost")
			}
			if !change && h.track.stats["idle_steps"] != 0 {
				t.Fatal("unexpected step")
			}
		})
	}
}
func TestIdleDisconnectedWaiter(t *testing.T) {
	// The first new POST disconnects before the in-flight idle ASK drains.
	// The second POST must still join that exact job before using its state.
	h := idleHandler(t, "ok", 48)
	started, cancelled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var released bool
	defer func() {
		if !released {
			close(release)
		}
	}()
	step := h.idle.advance
	h.idle.advance = func(ctx context.Context, ids, prior []int, s q4.Reservation, r *q4.Receipt) (*q4.Receipt, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		<-release
		return step(ctx, ids, prior, s, r)
	}
	serve(h, idleRequest())
	waitIdle(t, started)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	left := make(chan struct{})
	go func() { defer close(left); serve(h, idleRequest().WithContext(ctx)) }()
	waitIdle(t, cancelled)
	cancel()
	waitIdle(t, left)
	encoded := make(chan struct{})
	encode := h.encode
	h.encode = func(s string, n int) ([]int, error) {
		ids, e := encode(s, n)
		close(encoded)
		return ids, e
	}
	res := make(chan int, 1)
	go func() { res <- serve(h, idleRequest()).Code }()
	waitIdle(t, encoded)
	close(release)
	released = true
	select {
	case code := <-res:
		if code != 200 || h.track.stats["idle_steps"] != 1 || h.track.stats["skipped"] != 48 {
			t.Fatal(code, h.track.stats)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("next request could not resume")
	}
}

func TestIdleEditedHistory(t *testing.T) {
	for _, skip := range []int{48, 64} {
		h := idleHandler(t, "ok", skip)
		serve(h, idleRequest())
		waitIdle(t, h.idle.done)
		if h.track.previousEnd != 65 {
			t.Fatal("not prepared")
		}
		h.encode = func(string, int) ([]int, error) {
			out := idleIDs(92)
			out[50]++ // Only the older of the two prepared checkpoints can match.
			return out, nil
		}
		w := serve(h, idleRequest())
		if skip == 48 && (w.Code != 200 || h.track.stats["skipped"] != 48) {
			t.Fatal(h.track.stats)
		}
		if skip == 64 && (!strings.Contains(w.Body.String(), `"error"`) || h.track.scope != "") {
			t.Fatal("divergent restore accepted")
		}
	}
}

func TestIdleShutdownDrains(t *testing.T) {
	h := idleHandler(t, "ok", 0)
	started := make(chan struct{})
	step := h.idle.advance
	h.idle.advance = func(ctx context.Context, ids, prev []int, req q4.Reservation, r *q4.Receipt) (*q4.Receipt, error) {
		close(started)
		<-ctx.Done()
		return step(ctx, ids, prev, req, r)
	}
	serve(h, idleRequest())
	waitIdle(t, started)
	h.idle.shutdown()
	if !h.track.idle.interrupted || h.track.idle.steps != 1 || h.track.previousEnd != 49 {
		t.Fatal("unconfirmed idle job on shutdown")
	}
	if e := h.track.reset(); e != nil || h.track.scope != "" || h.track.previous != nil || h.track.previousEnd != 0 {
		t.Fatal("private state remained")
	}
}
