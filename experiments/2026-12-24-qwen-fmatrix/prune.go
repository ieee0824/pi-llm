//go:build qwf

package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Basis points of original nonzero FFN entries, independently per matrix.
var rates = []int{10, 25, 50, 100, 200, 500, 1000, 2000, 4000, 6000, 8000}
var magRates = []int{100, 500}

func ff(t q.Tensor) bool { return strings.Contains(t.Key, ".mlp.") && t.Cols != 0 }

type trial struct {
	Name, ModelSHA                    string
	BasisPoints, Removed, ChangedTop1 int
	Passed                            bool
	DeltaNLL                          float64
	Score                             score
}

func acceptance(q4, candidate metric) bool {
	return candidate.N > 0 && candidate.N == q4.N && candidate.KL <= .002 && candidate.Match*100 >= candidate.N*99 && candidate.NLL-q4.NLL <= .01
}
func makeTrial(name string, bp, removed int, b []byte, s score, base metric) trial {
	v := s.Total
	return trial{name, fmt.Sprintf("%x", sha256.Sum256(b)), bp, removed, v.N - v.Match, acceptance(base, v), v.NLL - base.NLL, s}
}

// Stable two-pass radix order on all positive FP32 score bits. Pack score
// and row-major position in one word. For ties, earlier positions go first.
func rankDigits(a []int8, sc []byte, norm []float32, k int, bps []int) ([]byte, int) {
	entries := make([]uint64, 0, len(a))
	for g := range len(a) / q.G {
		s := math.Float32frombits(q.LE.Uint32(sc[4*g:]) & 0x7fffffff)
		for j, v := range a[g*q.G:][:q.G] {
			if v == 0 {
				continue
			}
			i := g*q.G + j
			if v < 0 {
				v = -v
			}
			score := s * float32(v)
			if norm != nil {
				score *= norm[i%k]
			}
			key := math.Float32bits(score)
			must(key < 0x7f800000, "invalid pruning score")
			entries = append(entries, uint64(key)<<32|uint64(i))
		}
	}
	tmp := make([]uint64, len(entries))
	for _, shift := range []uint{32, 48} {
		var cnt [1 << 16]int
		for _, e := range entries {
			cnt[uint16(e>>shift)]++
		}
		off := 0
		for i, n := range cnt {
			cnt[i] = off
			off += n
		}
		for _, e := range entries {
			j := uint16(e >> shift)
			tmp[cnt[j]] = e
			cnt[j]++
		}
		tmp, entries = entries, tmp
	}
	// A single tier yields nested masks. Entries not pruned have rank 0.
	out := make([]byte, len(a))
	prev := 0
	for tier, bp := range bps {
		end := len(entries) * bp / 10000
		for _, x := range entries[prev:end] {
			out[uint32(x)] = byte(tier + 1)
		}
		prev = end
	}
	return out, len(entries)
}

type ranked struct {
	t       q.Tensor
	tier    []byte
	nonzero int
}

func rankFFN(b []byte, imp q.Importance, bps []int) []ranked {
	var list []ranked
	total := 0
	for _, t := range q.Layout() {
		if !ff(t) {
			continue
		}
		n := t.Rows * t.Cols
		a := codes(b[t.Off:][:n/2], t.Rows, t.Cols)
		var norm []float32
		if imp != nil {
			must(len(imp[t.Key]) == t.Cols, "missing activation norm")
			norm = make([]float32, t.Cols)
			for j, x := range imp[t.Key] {
				norm[j] = float32(math.Sqrt(x))
			}
		}
		tier, nnz := rankDigits(a, b[t.Scales:][:n/q.G*4], norm, t.Cols, bps)
		list = append(list, ranked{t, tier, nnz})
		total += nnz
	}
	must(total == 274583406 && len(list) == 72, "FFN baseline changed")
	return list
}

// b and m are updated incrementally with disjoint masks. Before a new
// ranking is used, both are recreated from the verified, unpruned QW41.
func applyTier(b []byte, m q.Model, list []ranked, tier int) int {
	n := 0
	for _, r := range list {
		t := r.t
		raw := b[t.Off:][:t.Rows*t.Cols/2]
		w := m[t.Key]
		for i, flag := range r.tier {
			if int(flag) != tier {
				continue
			}
			row, col := i/t.Cols, i%t.Cols
			pos := (row/16)*8*t.Cols + (col/8)*64 + (row%16)*4 + col%4
			shift := uint(col & 4)
			must(raw[pos]>>shift&15 != 8, "pruned duplicate")
			raw[pos] = (raw[pos] &^ (15 << shift)) | 8<<shift
			// Preserve signed zero produced by the signed multiplier.
			w[i] = math.Float32frombits(q.LE.Uint32(b[t.Scales+4*(i/q.G):]) & 0x80000000)
			n++
		}
	}
	return n
}

func develop() {
	cal, dev := questionLists()
	t, err := q.OpenTokenizer(*source)
	check(err)
	b := original()
	m, err := q.Expand(b)
	check(err)
	imp := q.Importance{}
	start := time.Now()
	examples(t, m, cal, imp)
	fmt.Printf("%d calibration prompts, %v\n", len(cal), time.Since(start))
	set := examples(t, m, dev, nil)
	baseline := evaluate("Q4", nil, set)
	trials := []trial{makeTrial("Q4", 0, 0, b, baseline, baseline.Total)}
	save("dev.json", trials)
	for _, rule := range []struct {
		name  string
		bp    []int
		input q.Importance
	}{{"act", rates, imp}, {"mag", magRates, nil}} {
		if rule.input == nil {
			m = nil
			b = nil
			runtime.GC()
			b = original()
			m, err = q.Expand(b)
			check(err)
		}
		list := rankFFN(b, rule.input, rule.bp)
		fmt.Printf("%s rank ready at %v\n", rule.name, time.Since(start))
		removed := 0
		for i, bp := range rule.bp {
			name := fmt.Sprintf("%s-%04d", rule.name, bp)
			removed += applyTier(b, m, list, i+1)
			expected := 0
			for _, r := range list {
				expected += r.nonzero * bp / 10000
			}
			must(removed == expected, "wrong pruning count")
			write(name+".sfm", b)
			z := evaluate(name, m, set)
			rec := makeTrial(name, bp, removed, b, z, baseline.Total)
			fmt.Printf("  dropped %d deltaNLL %+.6f pass %t elapsed %.1fs\n", removed, rec.DeltaNLL, rec.Passed, time.Since(start).Seconds())
			trials = append(trials, rec)
			save("dev.json", trials)
		}
	}
	must(len(trials) == 1+len(rates)+len(magRates) && slices.IsSorted(rates), "incomplete sweep")
}
