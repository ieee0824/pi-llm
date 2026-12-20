//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
)

// Find an unambiguous continuation in the first 80 tokens. Require the
// matching suffix and the earlier example not to overlap.
func longMatch(s []symbol) (int, symbol) {
	best := 0
	var candidate symbol
	ambiguous := false
	for i := 1; i < 80 && i < len(s); i++ {
		n := 0
		for n < i && i < len(s)-n-1 && s[i-1-n] == s[len(s)-1-n] {
			n++
		}
		if n > best {
			best, candidate, ambiguous = n, s[i], false
		} else if n == best && candidate != s[i] {
			ambiguous = true
		}
	}
	if best < 4 || ambiguous || candidate[0] < 256 {
		return 0, symbol{}
	}
	return best, candidate
}
func TestLongCopy(t *testing.T) {
	if os.Getenv("LONG_COPY") == "" {
		t.Skip("LONG_COPY required")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(nightRoot + "cool256/20480")
	mustWiki(e)
	d, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer d.close()
	g := d.(*metalDevice)
	type cell struct {
		n, hits, correct int
		passages         map[int]bool
		delta            [3]float64
	}
	var totals [2][3]cell
	var csv strings.Builder
	fmt.Fprintln(&csv, "passage,target,matched,correct,probability")
	var samples [][]symbol
	filename := "experiments/2026-12-20-long-generation-copy.csv"
	if os.Getenv("LONG_COPY") == "check" {
		filename = "experiments/2026-12-20-long-generation-copy-check.csv"
		for _, p := range longUnseen(c, 1025) {
			samples = append(samples, p.seq)
		}
	} else {
		for _, book := range readLongManifest(originalRoot + "manifest.json") {
			if book.Split != "test" {
				continue
			}
			raw := readLongText(originalRoot+"books/", book.ID)
			for j := range 6 {
				start := j * (len(raw) - 1025) / 6
				samples = append(samples, c.encode(string(raw[start : start+1025]))[:1025])
			}
		}
	}
	for passage, s := range samples {
		for pos := 0; pos < 1024; {
			from := max(0, pos-64)
			end := min(1024, from+256)
			seq := s[from : end+1]
			_, e := g.pixelBatch(m, c, [][]symbol{seq}, false)
			mustWiki(e)
			for k := max(pos, 79); k < end; k++ {
				label := k + 1
				n, x := longMatch(s[:label])
				p := 0.0
				correct := x == s[label]
				if n >= 4 {
					// Change only the label. Inputs and forward probabilities stay fixed.
					off := g.labels + k - from
					save := g.mem[off]
					g.mem[off] = float32(x[0])
					mustWiki(g.dispatch(m, false))
					p = math.Exp(-float64(g.mem[g.losses+k-from]))
					g.mem[off] = save
					if !(p >= 0 && p <= 1) {
						t.Fatal(p)
					}
					fmt.Fprintf(&csv, "%d,%d,%d,%t,%.9f\n", passage, label, n, correct, p)
				}
				for zone := range 2 {
					if zone == 1 && label <= 256 {
						continue
					}
					for i, limit := range []int{4, 6, 8} {
						z := &totals[zone][i]
						z.n++
						if n < limit {
							continue
						}
						if z.passages == nil {
							z.passages = map[int]bool{}
						}
						z.passages[passage] = true
						z.hits++
						if correct {
							z.correct++
						}
						for b, boost := range []float64{1, 2, 4} {
							z.delta[b] += math.Log2(1 + p*(math.Exp2(boost)-1))
							if correct {
								z.delta[b] -= boost
							}
						}
					}
				}
			}
			pos = end
		}
	}
	for zone, arr := range totals {
		for i, z := range arr {
			fmt.Printf("zone=%d match=%d targets=%d correct=%d/%d passages=%d", zone, 4+i*2, z.n, z.correct, z.hits, len(z.passages))
			for _, d := range z.delta {
				fmt.Printf(" %+.6f", d/float64(z.n))
			}
			fmt.Println()
		}
	}
	mustWiki(os.WriteFile(filename, []byte(csv.String()), 0644))
}

func TestLongMatch(t *testing.T) {
	for _, tc := range []struct {
		seq  string
		n    int
		want byte
	}{
		{"abcdXabcd", 4, 'X'},
		{"abcdXabcdYabcd", 0, 0},
		{"abcdXabcdXabcd", 4, 'X'},
		{"abcdXzabcdYzabcd", 5, 'Y'},
		{"abcdX" + strings.Repeat("0", 100) + "abcd", 4, 'X'},
		{strings.Repeat("0", 80) + "abcdXabcd", 0, 0},
		{"abcdabcd", 0, 0},
	} {
		var seq []symbol
		for _, x := range []byte(tc.seq) {
			seq = append(seq, symbol{int(x) + 256})
		}
		n, x := longMatch(seq)
		if n != tc.n || n > 0 && x[0] != int(tc.want)+256 {
			t.Errorf("%q got (%d,%v)", tc.seq, n, x)
		}
	}
}
