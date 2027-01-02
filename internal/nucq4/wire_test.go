package nucq4

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ieee0824/pi-llm/internal/nucq4/internal/testboard"
)

type exchange = [2]string

func scripted(t *testing.T, steps ...exchange) *Channel {
	t.Helper()
	q := NewChannel(testboard.Connect(t, steps...))
	q.Timeout = 3 * time.Second
	return q
}

const ready = "Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0"

func helloSteps() []exchange {
	return []exchange{{"", "READY pillm-nuc/1"}, {"PING", "PONG"}, {"CAPS", "RAM 1"}, {"VSTATE", State}, {"Q4 STATUS", ready},
		{"Q4 CHECK", "Q4 CHECK 80 1"}, {"VSTATE", State}, {"Q4 STATUS", ready}}
}
func TestResidentOwnership(t *testing.T) {
	steps := append(helloSteps(), exchange{"PING", "PONG"}, exchange{"VSTATE", State}, exchange{"Q4 STATUS", ready}, exchange{"DETACH", "DETACHED"})
	opened := 0
	b := Board{Persistent: true, Open: func(context.Context, time.Duration) (*Channel, error) {
		opened++
		return scripted(t, steps...), nil
	}}
	ctx := context.Background()
	for range 2 {
		err := b.With(ctx, func(q *Channel, h Hello) error {
			if h.State != State || h.Status != (Status{Pages, 1, 1}) {
				t.Fatalf("unexpected %+v", h)
			}
			if !errors.Is(b.Close(), ErrBusy) || !errors.Is(b.With(ctx, nil), ErrBusy) {
				t.Fatal("NUC must be exclusive")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Close(); err != nil || opened != 1 {
		t.Fatalf("opens %d: %v", opened, err)
	}
}
func TestReconnectOnlyBeforeASK(t *testing.T) {
	n := 0
	b := Board{Persistent: true, Open: func(context.Context, time.Duration) (*Channel, error) {
		n++
		steps := helloSteps()
		if n == 1 {
			steps = append(steps, exchange{"PING", ""})
		}
		if n == 2 {
			steps = append(steps, exchange{"Q4 ASK 1 0 123", ""})
		}
		if n > 2 {
			t.Fatal("active request replayed")
		}
		return scripted(t, steps...), nil
	}}
	ctx := context.Background()
	if err := b.With(ctx, func(*Channel, Hello) error { return nil }); err != nil {
		t.Fatal(err)
	}
	err := b.With(ctx, func(q *Channel, _ Hello) error { _, e := q.Decode(Request{IDs: []int{123}, Limit: 1}); return e })
	if !TransportError(err) || n != 2 {
		t.Fatalf("opens=%d %v", n, err)
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
}
func TestInvalidStatusAndFraming(t *testing.T) {
	for _, line := range []string{
		strings.Replace(ready, "1 1 491", "1 0 491", 1), strings.Replace(ready, "1 0", "1 1", 1),
		strings.Replace(ready, "491 491", "490 491", 1), ready + " 0", ready + "\r", "Q4 STATUS -1", "Q4 STATUS 漢字",
	} {
		if _, err := scripted(t, exchange{"Q4 STATUS", line}).Status(false); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	q := &Channel{Log: &bytes.Buffer{}}
	for _, s := range []string{"Q4 ASK 1 0 42", "Q4 SESSION USE private", "Q4 DRAFT ASK 2 0 22", "Q4 CHECK\nQUIT", "", strings.Repeat("a", 32768), "非ASCII"} {
		if q.Send(s) == nil {
			t.Errorf("allowed frame %.40q", s)
		}
	}
	if q.Log.(*bytes.Buffer).Len() != 0 {
		t.Fatal("logged private or invalid command")
	}
	for _, s := range []string{"+1", "01", "-2", "9999999999999999999999", "1 2", "1 ", " 1"} {
		if _, err := Numbers("X "+s, "X", 1); err == nil {
			t.Errorf("bad number %q", s)
		}
	}
	for _, w := range []Limits{{2048, 128}, {4096, 1024}, CurrentLimits} {
		line := fmt.Sprintf("Q4 LIMITS %d %d", w.Context, w.Output)
		if w.Output == 128 {
			line = Missing
		}
		if v, e := scripted(t, exchange{"Q4 LIMITS", line}).Limits(); e != nil || v != w {
			t.Errorf("%v: %v", v, e)
		}
	}
}
func TestReservationReceipts(t *testing.T) {
	s := Reservation{Scope: strings.Repeat("a", 32), End: 313, Slots: 2, Guide: true}
	n := 2 * SessionBytes
	for _, v := range []struct {
		before, why string
		ok          bool
	}{
		{"309 288", "hit", true}, {"0 0", "cold", true}, {"256 256", "guide", true}, {"0 288", "hit", false},
		{"0 0", "hit", false}, {"309 16", "hit", false}, {"309 289", "hit", false}, {"309 304", "scope", false},
		{"309 256", "bad", false}, {"309 240", "guide", false}, {"999 288", "hit", false}, {"0 0", "short", false},
	} {
		line := fmt.Sprintf("Q4 SESSION LAST %s 304 288 %d %s", v.before, n, v.why)
		_, e := ParseReceipt(line, 320, s)
		if (e == nil) != v.ok {
			t.Errorf("%s: %v", line, e)
		}
	}
	if _, err := ParseReceipt("Q4 SESSION LAST 0 0 0 0 0 memory", 320, s); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseReceipt("Q4 SESSION LAST 256 256 304 288 0 guide", 320, s); err == nil {
		t.Fatal("missing bytes")
	}
	if PublicGuide(make([]int, 320), 313) {
		t.Fatal("accepted private prefix")
	}
}
