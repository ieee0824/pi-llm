package nucq4

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestPlansAndLimits(t *testing.T) {
	n := 0
	for _, p := range plans {
		if p.selectable {
			n++
		}
	}
	if n != 414 || len(plans) != 440 || plans[Fast].extra() != expertBytes+routerBytes+denseBytes {
		t.Fatalf("selectable %d, total %d, extra %d", n, len(plans), plans[Fast].extra())
	}
	for _, o := range []Options{{}, {Q8: Fast, Threads: 4, Prefill: "mix4", Spec: "auto"}, {Threads: 2, Prefill: "off"}, {Baseline: true}, {Q8: "tx-qp-nt-ar-bc-du16-tvfast"}} {
		if err := o.Validate(); err != nil {
			t.Errorf("%+v: %v", o, err)
		}
	}
	for _, o := range []Options{{Threads: -1}, {Threads: 3}, {Q8: Fast, Threads: 1}, {Baseline: true, Threads: 1}, {Q8: "bad"}, {Prefill: "mix2"}, {Spec: "3"}, {Spec: "strict", Prefill: "pair4"}, {Spec: "off", Baseline: true}, {Q8: "qs-co-x-tvfast"}} {
		if o.Validate() == nil {
			t.Errorf("accepted %+v", o)
		}
	}
	ids := make([]int, MaxContext+1)
	for _, n := range []int{1, 128, 1024} {
		split := MaxContext + 1 - n
		if ValidateQuestion(ids[:split], n) != nil || !errors.Is(ValidateQuestion(ids[:split+1], n), ErrBounds) {
			t.Errorf("wrong context limit %d", n)
		}
	}
	for _, r := range []Request{{Limit: 1}, {IDs: []int{-1}, Limit: 1}, {IDs: []int{VocabSize}, Limit: 2}, {IDs: ids[:1], Limit: 0}, {IDs: ids[:1], Limit: 1025}} {
		if !errors.Is(ValidateQuestion(r.IDs, r.Limit), ErrBounds) {
			t.Errorf("accepted %+v", r)
		}
	}
}
func TestPredictionRejectsInvalidRanking(t *testing.T) {
	for _, s := range []string{"2 2 3f800000 00000000", "2 1 00000000 00000000", "2 1 3f800000 40000000", "2 1 7fc00000 00000000",
		"2 1 7f800000 00000000", "2 1 3F800000 00000000", "248320 1 3f800000 00000000", "-1 0 3f800000 00000000", "02 1 3f800000 00000000"} {
		if _, err := parseToken("Q4 TOKEN 0 "+s, 0); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	if _, err := parseToken("Q4 TOKEN 1 0 1 00000000 00000000", 1); err != nil {
		t.Fatal(err)
	}
}
func TestDecodeScores(t *testing.T) {
	// Upper and lower bounds live in different 512-element frames.
	var b strings.Builder
	b.WriteString("Q4 START 2 1\nQ4 INPUT 0\nQ4 TOKEN 1 248319 3 40000000 3f800000\nQ4 END 1 0 24\n")
	for i := range VocabSize {
		if i%512 == 0 {
			fmt.Fprintf(&b, "Q4 SCORES %d ", i)
		}
		switch i {
		case VocabSize - 1:
			b.WriteString("40000000")
		case 3:
			b.WriteString("3f800000")
		default:
			b.WriteString("bf800000")
		}
		if (i+1)%512 == 0 {
			b.WriteByte('\n')
		}
	}
	b.WriteString("Q4 DONE")
	q := scripted(t, exchange{"Q4 ASK 1 1 13 17", b.String()})
	progress := 0
	r, err := q.Decode(Request{IDs: []int{13, 17}, Limit: 1, Scores: true, Progress: func() { progress++ }})
	if err != nil {
		t.Fatal(err)
	}
	if r.Calls != 24 || progress != 1 || r.Visible() != 1 || r.Speed() != 0 || r.EOG || len(r.Scores) != 4*VocabSize {
		t.Fatal("incorrect result")
	}
	for i, want := range map[int]float32{0: -1, 3: 1, VocabSize - 1: 2} {
		if got := math.Float32frombits(binary.LittleEndian.Uint32(r.Scores[4*i:])); got != want {
			t.Errorf("at %d got %v", i, got)
		}
	}
}
func TestDecodeSession(t *testing.T) {
	req := &Reservation{strings.Repeat("e", 32), 33, 2, true}
	ids := make([]int, 34)
	var input strings.Builder
	fmt.Fprintln(&input, "Q4 START 34 3")
	for i := range 33 {
		fmt.Fprintln(&input, "Q4 INPUT", i)
	}
	input.WriteString("Q4 TOKEN 33 8 1 40000000 3f800000\nQ4 TOKEN 34 248046 0 40000000 3f800000\nQ4 END 2 1 99\nQ4 DONE")
	q := scripted(t, exchange{"Q4 SESSION", "Q4 SESSION 1 2"}, exchange{"Q4 SESSION USE " + req.Scope + " 33 2", "Q4 SESSION READY"},
		exchange{AppendIDs("Q4 ASK 3 0", ids), input.String()}, exchange{"Q4 SESSION LAST", fmt.Sprintf("Q4 SESSION LAST 33 32 32 0 %d hit", SessionBytes)})
	var seen []int
	r, err := q.Decode(Request{IDs: ids, Limit: 3, Session: req, OnTokenID: func(id int) { seen = append(seen, id) }})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seen, []int{8}) || r.Visible() != 1 || !r.EOG || r.Receipt == nil || r.Receipt.Skipped != 32 {
		t.Fatalf("unexpected result %+v", r)
	}
}

type guesses struct {
	ahead  int
	prompt []int
	after  [][]int
}

func (g *guesses) Prime(ids []int) { g.prompt = slices.Clone(ids) }
func (g *guesses) Propose(ids []int, n int) []int {
	g.after = append(g.after, slices.Clone(ids))
	if n == 6 {
		return []int{2, 3, 4}
	}
	if n == 4 {
		return []int{5, 6}
	} // invalid length must send an empty offer
	return []int{6}
}
func (g *guesses) Ahead() { g.ahead++ }
func TestDecodeDraftMismatch(t *testing.T) {
	q := scripted(t, exchange{"Q4 DRAFT", "Q4 DRAFT 1 3"},
		exchange{"Q4 DRAFT ASK 7 0 77", "Q4 START 1 7\nQ4 TOKEN 0 1 0 3f800000 00000000\nQ4 DRAFT 1 6"},
		exchange{"Q4 OFFER 1 2 3 4", "Q4 TOKEN 1 2 0 3f800000 00000000\nQ4 TOKEN 2 9 0 3f800000 00000000\nQ4 DRAFT 3 4"},
		exchange{"Q4 OFFER 3", "Q4 TOKEN 3 5 0 3f800000 00000000\nQ4 DRAFT 4 3"},
		exchange{"Q4 OFFER 4 6", "Q4 TOKEN 4 6 0 3f800000 00000000\nQ4 TOKEN 5 8 0 3f800000 00000000\nQ4 TOKEN 6 7 0 3f800000 00000000\nQ4 END 7 0 55\nQ4 DONE"})
	g := &guesses{}
	var seen []int
	r, err := q.Decode(Request{IDs: []int{77}, Limit: 7, Drafter: g, OnTokenID: func(id int) { seen = append(seen, id) }})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(g.prompt, []int{77}) || g.ahead != 3 || !slices.Equal(g.after[1], []int{1, 2, 9}) || r.Visible() != 7 || !slices.Equal(seen, []int{1, 2, 9, 5, 6, 8, 7}) {
		t.Fatalf("unexpected drafts %+v or target %v", g, seen)
	}
}
func TestRenderer(t *testing.T) {
	var b strings.Builder
	r := Renderer{Emit: func(s string) { b.WriteString(s) }}
	r.Push("a\xe3")
	r.Push("\x81")
	r.Push("\x82\x1b[2J\r\n\u202e\xf0")
	r.Finish()
	if b.String() != "aあ\\x1b[2J\\r\n\\u202e�" {
		t.Fatalf("display %q", b.String())
	}
	raw := []byte{3, 0, 0, 0, 0xe3, 0x81, 0x82, 0, 0, 0, 0}
	if p, e := ReadPieces(raw, 2); e != nil || !slices.Equal(p, []string{"あ", ""}) {
		t.Errorf("pieces %+v %v", p, e)
	}
	for _, bad := range [][]byte{nil, raw[:len(raw)-1], append(raw, 0), {0xff, 0xff, 0xff, 0xff}} {
		if _, err := ReadPieces(bad, 2); err == nil {
			t.Errorf("accepted invalid vocab %x", bad)
		}
	}
}
