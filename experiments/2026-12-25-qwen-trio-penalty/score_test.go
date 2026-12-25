package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Independent replay over committed IDs. This deliberately has no virtual
// token, vocabulary bitmap or candidate look-up table like the Pi.
func repeated(prefix []int, id, order int) bool {
	if len(prefix) < order {
		return false
	}
	query := append(slices.Clone(prefix[len(prefix)-order+1:]), id)
	for i := 0; i+order <= len(prefix); i++ {
		if slices.Equal(prefix[i:i+order], query) {
			return true
		}
	}
	return false
}

func discountWord(s string, k int) string {
	u, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		panic(err)
	}
	n := math.Float32frombits(uint32(u))
	factor := float32(k) / 100
	if n < 0 {
		n *= factor
	} else {
		n /= factor
	}
	return fmt.Sprintf("%08x", math.Float32bits(n))
}

func TestRepeatReference(t *testing.T) {
	for _, tc := range []struct {
		prefix    []int
		id, order int
		want      bool
	}{
		{nil, 4, 1, false},
		{[]int{1, 2}, 1, 1, true},
		{[]int{1, 1, 1}, 1, 4, false},
		{[]int{1, 1, 1, 1}, 1, 4, true},
		{[]int{1, 2, 3, 4, 1, 2, 3}, 4, 4, true},
		{[]int{1, 2, 3, 4, 1, 2, 3}, 2, 4, false},
	} {
		if repeated(tc.prefix, tc.id, tc.order) != tc.want {
			t.Error(tc)
		}
	}
	if discountWord("40000000", 200) != "3f800000" || discountWord("c0000000", 200) != "c0800000" {
		t.Fatal("sign or scale")
	}
}

func TestRealScoreReplay(t *testing.T) {
	// Record every cross-policy bit mismatch, including the development
	// control that failed. Do not silently absorb them with an epsilon.
	var diffs strings.Builder
	diffs.WriteString("run\tquestion\tcondition\tposition\tid\tfrom_A_fp32\tobserved_fp32\n")
	for _, test := range []struct{ stage, name string }{{"dev", "dev"}, {"check1", "heldout"}} {
		prompts := strings.Split(strings.TrimSpace(readFile(test.name+".txt")), "\n")
		for _, c := range []string{"B", "C", "D"} {
			var comparable, adjusted, onSecond, swapped, different int
			for q, prompt := range prompts {
				base := fmt.Sprintf("device/%s/%d-", test.stage, q+1)
				a := parse(base+"A.log", "A", prompt, false, nil)
				b := parse(base+c+".log", c, prompt, false, nil)
				fast := 0
				for i := 1; i < len(b.elapsed); i++ {
					if b.elapsed[i]-b.elapsed[i-1] < 10000 {
						fast++
					}
				}
				if fast != b.s["verified"] {
					t.Fatalf("%s%s: short intervals %d vs verified %d", base, c, fast, b.s["verified"])
				}
				for i := 0; i < min(len(a.rows), len(b.rows)); i++ {
					ar, br := a.rows[i], b.rows[i]
					for _, id := range []int{ar.id, ar.next} {
						expected := ar.score
						if id != ar.id {
							expected = ar.runner
						}
						var got string
						switch id {
						case br.id:
							got = br.score
						case br.next:
							got = br.runner
						default:
							continue
						}
						comparable++
						if repeated(a.ids[:i], id, b.s["repeat_n"]) {
							adjusted++
							if i > 0 && b.elapsed[i]-b.elapsed[i-1] < 10000 {
								onSecond++
							}
							expected = discountWord(expected, b.s["repeat_x100"])
						}
						if expected != got {
							fmt.Fprintf(&diffs, "%s\t%d\t%s\t%d\t%d\t%s\t%s\n", test.stage, q+1, c, i+1, id, expected, got)
							different++
						}
					}
					if ar.id != br.id {
						if ar.id == br.next && ar.next == br.id {
							swapped++
						}
						break
					}
				}
			}
			t.Logf("%s %s shared=%d discounted=%d discounted_in_short_step=%d swapped=%d bit_differences=%d", test.stage, c, comparable, adjusted, onSecond, swapped, different)
			if comparable == 0 || adjusted == 0 || onSecond == 0 || (test.stage == "check1" && different != 0) {
				t.Errorf("%s %s: check score replay", test.stage, c)
			}
		}
	}
	if diffs.String() != readFile("score-differences.tsv") {
		t.Errorf("replay deviations differ from the published record\n%s", diffs.String())
	}
}
