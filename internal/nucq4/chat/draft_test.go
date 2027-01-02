package chat

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func TestDraftGuesses(t *testing.T) {
	for _, line := range []string{"0 NaN", "0 +Inf", "0 -0.01", "0 1.01", "0 0.3 1", "0 .4 3 .5", "151936 .5", "77 .8 | 3 .1"} {
		if _, err := parseGuesses(line, 1); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
	b := &bridge{toTarget: map[int]int{3: 1, 4: 2, 5: 3}}
	for _, c := range []struct {
		line, policy string
		remaining    int
		want         []int
	}{
		{"3 .99 4 .95 5 .95", "utility", 4, []int{1, 2, 3}},
		{"3 .99 4 .95 5 .95", "utility", 3, []int{1}},
		{"3 .9 4 .1 5 .95", "utility", 4, []int{1}},
		{"3 .61 4 .1 5 .9", "utility", 4, nil},
		{"3 .7 4 .8 5 .95", "pipeline", 4, nil},
		{"3 .8 4 .75 5 .9", "pipeline", 4, []int{1}},
		{"3 .8 4 .8 5 .8", "pipeline", 4, []int{1, 2, 3}},
		{"3 .95 151643 1", "pipeline", 4, []int{1}},
	} {
		g, e := parseGuesses(c.line, 3)
		if e != nil {
			t.Fatal(e)
		}
		if got := b.choose(g, c.remaining, c.policy); !slices.Equal(got, c.want) {
			t.Errorf("%+v -> %v", c, got)
		}
	}
}

func TestDraftWaitsForMatchingPrefix(t *testing.T) {
	b := &bridge{target: []string{"a", "b"}, encode: map[string]int{"a": 3, "b": 4}, toTarget: map[int]int{3: 0, 4: 1}}
	owner := &drafts{policy: "utility", enabled: true}
	drafter, closeDraft := owner.request()
	defer closeDraft()
	w := drafter.(*worker)
	if len(w.Propose([]int{0}, 8)) != 0 || w.next.width != 0 {
		t.Fatal("must not stall waiting on late draft")
	}
	r := draftReply{[]guess{{3, 1}, {4, 1}, {3, 1}, {3, 1}}, b, []int{7}}
	w.replies <- r
	if got := w.Propose([]int{0, 1}, 7); !slices.Equal(got, []int{0}) {
		t.Fatalf("late offer %v", got)
	}
	w.Ahead()
	if j := <-w.jobs; !slices.Equal(j.ids, []int{7, 3, 4}) || j.width != 5 {
		t.Fatal(j)
	}
	w.replies <- r
	if len(w.Propose([]int{0, 1, 1}, 6)) != 0 {
		t.Fatal("wrong committed token")
	}
	w.Ahead()
	if j := <-w.jobs; j.width != 4 || !slices.Equal(j.ids, []int{7, 3, 4, 4}) {
		t.Fatal(j)
	}
}
func TestMissingHelper(t *testing.T) {
	d := &drafts{enabled: true, helper: filepath.Join(t.TempDir(), "missing"), overlap: true}
	w, end := d.request()
	w.Prime([]int{1, 2})
	end()
	if d.enabled {
		t.Fatal("failed draft not disabled")
	}
	if x, closeDraft := d.request(); x != nil {
		t.Fatal("unexpected retry")
	} else {
		closeDraft()
	}
}

// Opt-in integration check. Uses only the native tokenizer and small model,
// no LAN connection, model download, or user prompts.
func TestLocalHelpers(t *testing.T) {
	root := os.Getenv("NUC_Q4_TEST_LOCAL")
	if root == "" {
		t.Skip("set NUC_Q4_TEST_LOCAL to the checkout with built helpers")
	}
	v, err := q4.OpenVocab(root, true)
	if err != nil {
		t.Fatal(err)
	}
	d := &drafts{enabled: true, policy: "utility", target: v.Pieces, helper: filepath.Join(root, q4.Build, "draft"), model: smallModel, overlap: true}
	if err = d.load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if id := v.Pieces[248045]; id != "" && len(d.mapping.forward(nil, []int{248045})) != len(id) {
		t.Fatal("control must map as literal bytes")
	}
	for _, x := range d.mapping.forward(nil, []int{248045, 248046}) {
		if x >= coderControl {
			t.Fatal("control leaked")
		}
	}
	ids, err := v.Encode("Only output numbers 1 to 9 separated by spaces.", 1)
	if err != nil {
		t.Fatal(err)
	}
	suffix, err := v.Suffix()
	if err != nil || bodyEnd(ids, suffix) == 0 {
		t.Fatal("invalid suffix", err)
	}
	workerImpl, end := d.request()
	w := workerImpl.(*worker)
	w.Prime(ids)
	select {
	case r, ok := <-w.replies:
		if !ok {
			t.Fatalf("draft closed: %v", <-w.done)
		}
		if len(r.rows) == 0 || len(r.base) == 0 {
			t.Fatal("empty draft")
		}
		t.Logf("received %d predictions from %d prompt tokens", len(r.rows), len(r.base))
	case <-time.After(32 * time.Second):
		t.Fatal("draft timeout")
	}
	end()
	if !d.enabled {
		t.Fatal("shutdown failed")
	}
	if p := os.Getenv("NUC_Q4_TEST_GUIDE"); p != "" {
		raw, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		ids, e = v.Encode(strings.TrimSpace(string(raw))+"\nuser: Return only the number 8.", 1)
		if e != nil || !q4.PublicGuide(ids, bodyEnd(ids, suffix)) {
			t.Fatal("public header", e)
		}
	}
}
func TestSlowVocabularyDoesNotHoldTurn(t *testing.T) {
	loaded := make(chan struct{})
	d := &drafts{enabled: true, overlap: true, loaded: loaded}
	w, finish := d.request()
	w.Prime([]int{1, 2})
	if len(w.Propose([]int{3}, 4)) != 0 {
		t.Fatal("unavailable guesses")
	}
	ended := make(chan struct{})
	go func() { finish(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("late vocabulary held the answer")
	}
	if !d.enabled {
		t.Fatal("slow vocabulary disabled the launcher")
	}
	// Publishing a real failure on this shared loading channel must still
	// disable future speculation. No second attempt or helper should start.
	d.loadErr = os.ErrNotExist
	close(loaded)
	next, end := d.request()
	next.Prime([]int{4, 5})
	select {
	case <-next.(*worker).ready:
	case <-time.After(time.Second):
		t.Fatal("vocabulary error not observed")
	}
	end()
	if d.enabled {
		t.Fatal("helper failure was ignored")
	}
}

func TestPreloadStops(t *testing.T) {
	d := &drafts{enabled: true, overlap: true, helper: filepath.Join(t.TempDir(), "missing")}
	stop := d.preload(context.Background())
	stop()
	if d.loadErr == nil || d.mapping != nil {
		t.Fatal("missing helper")
	}
	select {
	case <-d.loaded:
	default:
		t.Fatal("loader not reaped")
	}
}
