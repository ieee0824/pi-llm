package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const probeDir = "device/probe/"

func TestPiRepeatedDigit(t *testing.T) {
	a := parseLimit(probeDir+"ones-1.00.log", "ones-off", "1111111111", false, nil, 7)
	b := parseLimit(probeDir+"ones-1.20.log", "D", "1111111111", false, nil, 7)
	if !slices.Equal(a.in, b.in) || b.s["verified"] != 2 || len(b.elapsed) != 7 {
		t.Fatal("unexpected digit verification trace")
	}
	for i := 1; i < len(b.elapsed); i++ {
		if (b.elapsed[i]-b.elapsed[i-1] < 10000) != (i == 4 || i == 6) {
			t.Fatalf("unexpected fast position %d", i+1)
		}
	}
	checkDigit(t, a.rows, b.rows)
}

func TestPiChat(t *testing.T) {
	for _, state := range []string{"before", "after"} {
		verifyStatus(probeDir+state+".txt", "616d01b8")
	}
	d := parse("device/dev/4-D.log", "D", "Goでhello worldやって", false, nil)
	chat := readFile(probeDir + "chat.txt")
	if !strings.Contains(chat, "greedy repeat_penalty=1.20 repeat_ngram=4 history=output") ||
		!strings.Contains(chat, "CPU+GPU Y") || !strings.Contains(chat, d.text) || !strings.Contains(chat, " tok/s") {
		t.Fatal("chat does not reproduce the recorded D answer")
	}
}

func TestPiNinthToken(t *testing.T) {
	for _, c := range []string{"A", "B", "C", "D"} {
		whole := parse("device/dev/2-"+c+".log", c, "x86 asmは？", false, nil)
		var pair [2]answer
		for j, n := range []int{8, 9} {
			x := parseLimit(fmt.Sprintf("%sx86-%s-%d.log", probeDir, c, n), c, whole.prompt, false, nil, n)
			if !slices.Equal(x.in, whole.in) || !slices.Equal(x.rows, whole.rows[:n]) {
				t.Errorf("%s/%d: short prefix differs from original trace", c, n)
			}
			pair[j] = x
		}
		delta := func(name string) int { return pair[1].s[name] - pair[0].s[name] }
		full := 0
		if c == "B" || c == "C" {
			full = 1
		}
		if delta("full_rescan") != full || delta("search_n") != 1-full ||
			delta("proposed") != 0 || delta("verified") != 0 || delta("offered") != 1 {
			t.Errorf("%s: unexpected path at the first score discrepancy", c)
		}
		r := pair[1].rows[8]
		t.Logf("%s token9=(%d %s %d %s) dt_us=%d changes: proposed=%d verified=%d offered=%d shortlist=%d search_n=%d full_rescan=%d", c, r.id, r.score, r.next, r.runner, pair[1].elapsed[8]-pair[1].elapsed[7], delta("proposed"), delta("verified"), delta("offered"), delta("shortlist"), delta("search_n"), delta("full_rescan"))
	}
}
