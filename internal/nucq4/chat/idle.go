package chat

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type idleStats struct {
	scheduled, interrupted, failed bool
	steps                          int
	elapsed                        time.Duration
}

// The worker never competes for a request slot or starts a new connection.
// Cancellation can race with the last foreground flush, so queue admission
// cancels under the same lock used to check for an existing waiter.
type idlePrep struct {
	delay   time.Duration
	encode  func(context.Context, string, int) ([]int, error)
	advance func(context.Context, []int, []int, q4.Reservation, *q4.Receipt) (*q4.Receipt, error)

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func newIdlePrep(interactive bool, t *tracker, v *q4.Vocab, b *q4.Board) (*idlePrep, error) {
	if mode, ok := os.LookupEnv("NUC_IDLE_PREFILL"); ok {
		switch mode {
		case "0":
			return nil, nil
		case "1":
		default:
			return nil, errors.New("NUC_IDLE_PREFILL: 0, 1")
		}
	}
	if !interactive || t == nil || t.slots == 0 || !b.Persistent {
		return nil, nil
	}
	return &idlePrep{delay: time.Second, encode: v.EncodeContext, advance: b.Advance}, nil
}

func (p *idlePrep) interrupt() <-chan struct{} {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
	}
	return p.done
}

// Called only after the HTTP server has stopped accepting work and drained.
func (p *idlePrep) shutdown() {
	if done := p.interrupt(); done != nil {
		<-done
	}
}

func (h *handler) scheduleIdle(s *response, r *q4.Result) {
	p, t := h.idle, h.track
	if p == nil || s.answer == nil || !r.EOG || s.c.input == "" || s.disconnected() ||
		t.scope == "" || r.Receipt == nil || len(r.Receipt.Points) == 0 ||
		strings.TrimSpace(s.answer.String()) == "" {
		return
	}
	// The response has ended. Use precisely the text sent to OpenCode,
	// including any warnings, not the old assistant suffix or raw token IDs.
	input, answer := s.c.input, s.answer.String()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(h.wait) > 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	p.cancel, p.done = cancel, done
	t.idle = idleStats{scheduled: true}
	saved := r.Receipt
	go func() {
		defer close(done)
		defer cancel()
		timer := time.NewTimer(p.delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			t.idle.interrupted = true
			return
		case <-timer.C:
		}
		start := time.Now()
		p.prepare(ctx, t, saved, input+"\nassistant: "+answer)
		t.idle.elapsed = time.Since(start)
		t.idle.interrupted = ctx.Err() != nil
	}()
}

func (p *idlePrep) prepare(ctx context.Context, t *tracker, saved *q4.Receipt, history string) {
	ids, err := p.encode(ctx, history, 1)
	if err != nil || ctx.Err() != nil {
		return
	}
	end := bodyEnd(ids, t.suffix)
	base := saved.Points[0]
	if end <= base+16 || base >= len(t.previous) || !slices.Equal(ids[:base], t.previous[:base]) {
		return
	}
	for pos := base + 16; pos < end && ctx.Err() == nil; pos += 16 {
		// The guest only saves multiples of 16 strictly before End.
		// Use one further known token, and never the next user message.
		part := ids[: pos+1 : pos+1]
		req := q4.Reservation{Scope: t.scope, Slots: t.slots, End: len(part), Guide: t.guide && q4.PublicGuide(part, len(part))}
		next, e := p.advance(ctx, part, t.previous, req, saved)
		if e != nil {
			// A cancelled preflight changed nothing. After an uncertain
			// ASK the next foreground request must start a fresh scope.
			t.idle.failed = !errors.Is(e, context.Canceled)
			return
		}
		saved = next
		t.previous, t.previousEnd = part, len(part)
		t.idle.steps++
	}
}
