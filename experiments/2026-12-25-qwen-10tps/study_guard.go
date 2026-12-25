//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Compare the best screened score to the observed distribution, including
// a background sample of words outside the frequency-based shortlist.
// A miss is evaluated on the original prefix (teacher forcing).
type screenDatum struct {
	scores       []float32
	miss1, miss2 bool
}

var guardNames = []string{"raw", "raw_plus_gap", "z", "z_cold", "z_low", "z_freq", "outside", "norm", "expected", "history"}

func features(sc []float32, n int, sample []int, z []float32) []float32 {
	best, second := top(sc[:n])
	raw := sc[best]
	gap := raw - sc[second]
	stats := func(x []float32) (float32, float32, float32) {
		var s, t float64
		peak := float32(-1e5)
		for _, v := range x {
			s += float64(v)
			t += float64(v) * float64(v)
			peak = max(v, peak)
		}
		mean := s / float64(len(x))
		std := math.Sqrt(max(1e-9, t/float64(len(x))-mean*mean))
		return float32(mean), float32(std), peak
	}
	mu, sd, _ := stats(sc[:256])
	bg, bd, far := stats(sc[n:])
	rare, rd, peak := stats(sc[1536:3072])
	freq, fs, _ := stats(sc[:1536])
	var norm float32
	for _, v := range z {
		norm += v * v
	}
	bonus := float32(0)
	if best < 256 || slices.Contains(sample, best) {
		bonus = 3
	}
	a := []float32{raw, raw + gap/2, (raw - mu) / sd, (raw - bg) / bd, (raw - rare) / rd, (raw - freq) / fs, raw - max(far, peak), (raw - mu) / float32(math.Sqrt(float64(norm))), raw - bg - bd*4, raw + bonus}
	if !riskMode {
		return a
	}
	// Summaries use rank bands of the static shortlist. The only
	// request-specific words are present in the causal prefix already.
	seen := float32(0)
	if slices.Contains(sample, best) {
		seen = 1
	}
	a = append(a, gap, seen, float32(math.Log(float64(min(6144, best)+1))), raw-far, float32(math.Sqrt(float64(norm))))
	for _, b := range [][2]int{{0, 256}, {256, 1536}, {1536, 3072}, {3072, 6144}, {n, len(sc)}} {
		avg, std, hi := stats(sc[b[0]:b[1]])
		a = append(a, raw-avg, std, raw-hi)
	}
	return a
}
func guardData(emb []float32, set []sample, ids []int, base int) []screenDatum {
	return guardProbeData(emb, set, ids, base, base)
}
func guardProbeData(emb []float32, set []sample, ids []int, base, probeStart int) []screenDatum {
	const probes = 512
	var out []screenDatum
	for _, s := range set {
		sorted := make([]int, pieces)
		pool := make([]int, 0, base+len(s.IDs)+probes)
		add := func(x int) int {
			if sorted[x] == 0 {
				pool = append(pool, x)
				sorted[x] = len(pool)
			}
			return sorted[x] - 1
		}
		for _, id := range ids[:base] {
			add(id)
		}
		hist := make([]int, len(s.IDs))
		for i, x := range s.IDs {
			hist[i] = add(x)
		}
		off := len(pool)
		for i := 0; len(pool) < off+probes; i++ {
			// A fixed probe may duplicate an input word. Never filter it using the continuation.
			pool = append(pool, ids[probeStart+(i*6967+42)%(len(ids)-probeStart)])
		}
		w := make([]float32, len(pool)*d)
		for i, id := range pool {
			copy(w[i*d:], emb[id*d:][:d])
		}
		y := make([]float32, len(pool)*s.Tail)
		product(s.Hidden, w, y, s.Tail, len(pool), d)
		n := base
		for i := range s.Tail {
			sc := y[i*len(pool):][:len(pool)]
			h := hist[:len(hist)-s.Tail+i]
			if i == 0 {
				for _, v := range h {
					n = max(n, v+1)
				}
			} else {
				n = max(n, h[len(h)-1]+1)
			}
			a, b := top(sc[:n])
			tmp := append(slices.Clone(sc[:n]), sc[off:]...)
			f := features(tmp, n, h, s.Hidden[i*d:][:d])
			out = append(out, screenDatum{f, pool[a] != s.Top[i], pool[b] != s.Runner[i]})
		}
	}
	return out
}
func guardStudy() {
	var dev, valid []sample
	load("dev", &dev)
	load(shard(12), &valid)
	groups := [][]sample{dev[:2], dev[2:5], dev[5:6], dev[6:], valid}
	ids := frequency(12)
	emb := model()[q.Emb]
	for _, base := range []int{3072, 6144, 9216, 12288} {
		fmt.Printf("base=%d\n", base)
		sets := make([][]screenDatum, len(groups))
		for i, g := range groups {
			sets[i] = guardData(emb, g, ids, base)
		}
		if base == 6144 {
			probe := make([]int, 512)
			for i := range probe {
				probe[i] = ids[base+(i*6967+42)%(len(ids)-base)]
			}
			var wire []byte
			for _, id := range append(slices.Clone(ids[:base]), probe...) {
				wire = q.LE.AppendUint32(wire, uint32(id))
			}
			check(os.WriteFile(work+"/gate-6144.bin", wire, 0644))
			fmt.Printf(" gate=%x\n", sha256.Sum256(wire))
			for _, shift := range []float32{0.5, 0, -.5, -1, -1.5, -2, -3, -4} {
				fmt.Printf(" offset=%+.1f fallback/misses/second-changes", shift)
				for _, set := range sets {
					back, miss, second := 0, 0, 0
					for _, row := range set {
						f := row.scores
						accept := f[0] >= 24.1+shift || f[3] >= 10.5+shift*0.5 || f[6] >= 9.5+shift || f[8] >= 16.25+shift
						if !accept {
							back++
						} else if row.miss1 {
							miss++
						} else if row.miss2 {
							second++
						}
					}
					fmt.Printf(" %.1f%%/%d/%d", 100*float64(back)/float64(len(set)), miss, second)
				}
				fmt.Println()
			}
		}
		for j, name := range guardNames {
			// Exploratory lower limit on full evaluations at zero observed misses
			// with each statistic. The threshold is fitted, NOT a held-out result.
			worst := float32(-1e6)
			for _, set := range sets {
				for _, s := range set {
					if s.miss1 {
						worst = max(worst, s.scores[j])
					}
				}
			}
			fmt.Printf(" %s limit=%.5f fallback/second-changes", name, worst)
			for _, set := range sets {
				n, miss := 0, 0
				for _, s := range set {
					if s.scores[j] <= worst {
						n++
					} else if s.miss2 {
						miss++
					}
				}
				fmt.Printf(" %.1f%%/%d", 100*float64(n)/float64(len(set)), miss)
			}
			fmt.Println()
		}
	}
}
