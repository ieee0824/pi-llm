package chat

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func TestCheckpointCandidates(t *testing.T) {
	suffix := []int{71, 72, 73, 74, 75, 76, 77}
	ids := func(n int) []int { return append(make([]int, n), suffix...) }
	check := func(prev, ids []int) (int, int, int, int) {
		end := bodyEnd(ids, suffix)
		l, one, two := compare(prev, ids, bodyEnd(prev, suffix), end)
		return l, one, two, end
	}
	prev, current := ids(4059), ids(4175)
	if l, a, b, e := check(prev, current); l != 4059 || a != 4048 || b != 4048 || e != 4175 {
		t.Fatal(l, a, b, e)
	}
	current[4047] = 1
	if l, a, b, e := check(prev, current); l != 4047 || a != 0 || b != 4032 || e != 4175 {
		t.Fatal(l, a, b, e)
	}
	if l, a, b, e := check(prev, current[:len(current)-1]); l+a+b+e != 0 {
		t.Fatal(l, a, b, e)
	}
	for n, want := range map[int]int{16: 0, 32: 0, 33: 32, 48: 32, 49: 48} {
		if _, a, _, _ := check(ids(n), ids(n)); a != want {
			t.Fatal(n, a, want)
		}
	}
	for n, want := range map[int]int{49: 32, 65: 0} {
		if _, _, b, _ := check(ids(n), ids(n-1)); b != want {
			t.Fatal(n, b, want)
		}
	}
}
func TestSessionIdentityAndPrivacy(t *testing.T) {
	h := http.Header{}
	h.Set("x-opencode-session-id", "ses_0000abcd")
	h.Set("x-opencode-session", "ses_0000abcd")
	if conversation(h) != "ses_0000abcd" {
		t.Fatal(h)
	}
	h.Add("x-opencode-session", "ses_0000abcd")
	if conversation(h) != "" {
		t.Fatal("duplicate header")
	}
	h.Set("x-opencode-session", "ses_1234abcd")
	if conversation(h) != "" {
		t.Fatal("conflicting headers")
	}
	h.Del("x-opencode-session-id")
	var clears int
	tr := &tracker{slots: 2, suffix: []int{5, 8}, clear: func() error { clears++; return nil }}
	ids := append(make([]int, 32), 5, 8)
	if r, e := tr.begin(h, ids); r != nil || e != nil {
		t.Fatal("short request")
	}
	ids = append(make([]int, 54), 5, 8)
	r, e := tr.begin(h, ids)
	if e != nil || r == nil || len(r.Scope) != 32 || r.Scope == conversation(h) || r.Slots != 2 || r.End != 54 {
		t.Fatal(r, e)
	}
	result := &q4.Result{Tokens: []q4.Prediction{{ID: 9}, {ID: 11}}, Receipt: &q4.Receipt{Reason: "cold"}, Draft: []int{1, 2, 7, 4}, Times: []float64{.1, .2}}
	if e := tr.accept(ids, result); e != nil {
		t.Fatal(e)
	}
	more := append(append([]int{}, ids...), 9, 11, 5, 8)
	next, e := tr.begin(h, more)
	if e != nil || r.Scope != next.Scope || tr.stats["generation_match"] != true || tr.stats["two"] != 48 {
		t.Fatal(next, e, tr.stats)
	}
	result.Receipt = &q4.Receipt{Skipped: 32, Reason: "hit"}
	if tr.accept(more, result) == nil {
		t.Fatal("invalid guest restoration")
	}
	result.Receipt.Skipped = 48
	if e := tr.accept(more, result); e != nil {
		t.Fatal(e)
	}
	tr.path = filepath.Join(t.TempDir(), "stats")
	now := time.Now()
	result.Started, result.Done = now, now
	tr.log(result, timings{received: now, ready: now, encoded: now})
	raw, e := os.ReadFile(tr.path)
	if e != nil || !json.Valid(raw) || bytes.Contains(raw, []byte(r.Scope)) || bytes.Contains(raw, []byte(conversation(h))) || !bytes.Contains(raw, []byte(`"draft_accepted":4`)) {
		t.Fatal(e, string(raw))
	}
	h.Set("x-opencode-session", "ses_NewConvo")
	fresh, e := tr.begin(h, more)
	if e != nil || fresh.Scope == r.Scope || clears != 1 || tr.stats["previous"] != 0 {
		t.Fatal("switch", e)
	}
	h.Set("x-opencode-session", "bad")
	if r, e := tr.begin(h, more); r != nil || e != nil || clears != 2 {
		t.Fatal("invalid identity", r, e)
	}
	tr.discard()
	if clears != 2 {
		t.Fatal("duplicate clear")
	}
}
