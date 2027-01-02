package nucq4

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAdvance(t *testing.T) {
	s := Reservation{Scope: strings.Repeat("a", 32), End: 49, Slots: 2}
	prev := &Receipt{Points: []int{32}, Bytes: SessionBytes, Reason: "cold"}
	if prev.line() != fmt.Sprintf("Q4 SESSION LAST 0 0 32 0 %d cold", SessionBytes) {
		t.Fatal(prev.line())
	}
	ids := make([]int, 49)
	ids[48] = 7
	var answer strings.Builder
	fmt.Fprintln(&answer, "Q4 START 49 1")
	for i := range 48 {
		fmt.Fprintln(&answer, "Q4 INPUT", i)
	}
	fmt.Fprint(&answer, "Q4 TOKEN 48 1 2 3f800000 00000000\nQ4 END 1 0 4\nQ4 DONE")
	for _, tc := range []struct {
		name, frame string
		ok          bool
	}{
		{"hit", "37 32 48 32 %d hit", true}, {"miss", "37 0 48 32 %d miss", false},
		{"wrong prefix", "36 32 48 32 %d hit", false}, {"long prefix", "38 32 48 32 %d hit", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := scripted(t, exchange{"Q4 SESSION LAST", prev.line()}, exchange{"Q4 SESSION", "Q4 SESSION 1 2"},
				exchange{"Q4 SESSION USE " + s.Scope + " 49 2", "Q4 SESSION READY"},
				exchange{AppendIDs("Q4 ASK 1 0", ids), answer.String()},
				exchange{"Q4 SESSION LAST", fmt.Sprintf("Q4 SESSION LAST "+tc.frame, 2*SessionBytes)},
				exchange{"VSTATE", State}, exchange{"Q4 STATUS", ready}, exchange{"DETACH", "DETACHED"})
			b := Board{Persistent: true, q: q, hello: Hello{Status{Pages, 1, 1}, State}}
			got, e := b.Advance(context.Background(), ids, ids[:37], s, prev)
			if tc.ok != (e == nil) || tc.ok && (got.Skipped != 32 || got.Points[0] != 48) {
				t.Fatal(got, e)
			}
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAdvanceRequiresLiveCheckpoint(t *testing.T) {
	s := Reservation{Scope: strings.Repeat("b", 32), End: 49, Slots: 1}
	saved := &Receipt{Points: []int{32}, Bytes: SessionBytes, Reason: "cold"}
	ids := make([]int, 49)
	prev := make([]int, 39)
	b := Board{Persistent: true, hello: Hello{Status{Pages, 1, 1}, State}, Open: func(context.Context, time.Duration) (*Channel, error) { t.Fatal("reopened"); return nil, nil }}
	ctx := context.Background()
	if _, e := b.Advance(ctx, ids, prev, s, saved); e == nil {
		t.Fatal("no connection")
	}
	for _, tc := range []struct {
		reply string
		steps []exchange
	}{
		{"", nil}, {"ERROR Q4 no session", nil},
		{saved.line(), []exchange{{"Q4 SESSION", Missing}}},
		{saved.line(), []exchange{{"Q4 SESSION", "Q4 SESSION 1 2"}, {"Q4 SESSION USE " + s.Scope + " 49 1", "Q4 SESSION READY"}, {AppendIDs("Q4 ASK 1 0", ids), ""}}},
	} {
		b.q = scripted(t, append([]exchange{{"Q4 SESSION LAST", tc.reply}}, tc.steps...)...)
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, e := b.Advance(cancelled, ids, prev, s, saved); !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
		b.busy.Store(true)
		if _, e := b.Advance(ctx, ids, prev, s, saved); !errors.Is(e, ErrBusy) {
			t.Fatal(e)
		}
		b.busy.Store(false)
		prev[31] = 1
		if _, e := b.Advance(ctx, ids, prev, s, saved); e == nil {
			t.Fatal("changed history")
		}
		prev[31] = 0
		if _, e := b.Advance(ctx, ids, prev, s, nil); e == nil {
			t.Fatal("no saved point")
		}
		if _, e := b.Advance(ctx, ids, prev, s, saved); e == nil || b.q != nil {
			t.Fatal("must not retry a failed preflight or ASK", e)
		}
	}
}
