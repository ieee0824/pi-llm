//go:build qwf

package main

import (
	"bufio"
	"fmt"
	"math/bits"
	"os"
	"slices"
	"strconv"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type hist16 [16]int
type sparsity struct {
	Groups [33]int
	Tiles  [129]int
}
type methodStats [2][5]sparsity

var mappings = [...]string{"upper", "center", "topMatrix", "top128", "top32"}

func (h hist16) top() (out [2]uint16) {
	var mask uint16
	for k := 1; k <= 8; k++ {
		p := 0
		for j := 1; j < 16; j++ {
			if h[j] > h[p] {
				p = j
			}
		}
		mask |= 1 << p
		h[p] = -1
		if k == 4 {
			out[0] = mask
		}
	}
	out[1] = mask
	return
}

// Each mask identifies the values that require no correction. For a
// non-contiguous dictionary the first entry serves as a base for misses.
func missing(h hist16, mask uint16) int {
	n := 0
	for rest := ^mask; rest != 0; rest &= rest - 1 {
		n += h[bits.TrailingZeros16(rest)]
	}
	return n
}
func frequent(a []int8) (h hist16) {
	for _, x := range a {
		h[x+8]++
	}
	return
}
func (s *methodStats) add(a []int8, fixed [2]uint16) {
	must(len(a)%128 == 0, "128 columns required")
	for start := 0; start < len(a); start += 128 {
		var group [4]hist16
		var all hist16
		var local [4][2]uint16
		for j := range 4 {
			g := frequent(a[start+j*32:][:32])
			group[j] = g
			for x, n := range g {
				all[x] += n
			}
			local[j] = g.top()
		}
		top := all.top()
		for b, upper := range [2]uint16{0x1111, 0x5555} {
			center := [2]uint16{0x03c0, 0x0ff0}[b]
			var nnz [5]int
			for j, h := range group {
				for mode, mask := range [5]uint16{upper, center, fixed[b], top[b], local[j][b]} {
					n := missing(h, mask)
					s[b][mode].Groups[n]++
					nnz[mode] += n
				}
			}
			for mode, n := range nnz {
				s[b][mode].Tiles[n]++
			}
		}
	}
}

func (s *methodStats) merge(other *methodStats) {
	for b := range s {
		for i := range s[b] {
			dst, src := &s[b][i], &other[b][i]
			for j, n := range src.Groups {
				dst.Groups[j] += n
			}
			for j, n := range src.Tiles {
				dst.Tiles[j] += n
			}
		}
	}
}
func quantile(h []int, total, percentage int) int {
	c := 0
	for i, n := range h {
		c += n
		if 100*c >= percentage*total {
			return i
		}
	}
	panic("incomplete histogram")
}
func (s *sparsity) totals() (int, int, int) {
	var n, d, fit, groups, gd int
	for i, m := range s.Tiles {
		n += 128 * m
		d += i * m
		if i <= 16 {
			fit += m
		}
	}
	for i, m := range s.Groups {
		groups += 32 * m
		gd += i * m
	}
	must(n == groups && d == gd && n > 0, "inconsistent counts")
	return n, d, fit
}
func pct(a, b int) float64 { return 100 * float64(a) / float64(b) }
func layer(t q.Tensor) int {
	if t.Key == q.Emb {
		return -1
	}
	v, err := strconv.Atoi(strings.Split(t.Key, ".")[2])
	check(err)
	return v
}
func held(t q.Tensor, row int) bool {
	if t.Key == q.Emb {
		return row >= q.V*3/4/rowsPerBlock*rowsPerBlock
	}
	return layer(t) >= 18
}

func survey(b []byte) {
	summary, e := os.Create(path("sparsity.csv"))
	check(e)
	dist, e := os.Create(path("histogram.csv"))
	check(e)
	w, z := bufio.NewWriter(summary), bufio.NewWriter(dist)
	fmt.Fprintln(w, "scope,name,bits,base,coefficients,nonzero,zero_pct,zero_groups32,tiles128,fit16,fit16_pct,p50_nnz128,p95_nnz128,max_nnz128")
	fmt.Fprintln(z, "scope,name,bits,base,group,nnz,frequency")
	emit := func(scope, key string, v *methodStats) {
		for j := range v {
			for i, method := range mappings {
				x := &v[j][i]
				n, d, fit := x.totals()
				nt := n / 128
				pp := func(p int) int { return quantile(x.Tiles[:], nt, p) }
				fmt.Fprintf(w, "%s,%s,%d,%s,%d,%d,%.6f,%d,%d,%d,%.6f,%d,%d,%d\n", scope, key, j+2, method, n, d, pct(n-d, n), x.Groups[0], nt, fit, pct(fit, nt), pp(50), pp(95), pp(100))
				if scope == "all" {
					must(n == q.Weights, "incomplete model")
					fmt.Printf("%d %-10s %9d/%d residuals, zero %.4f%%, fit %.4f%%, nnz/128 p50 %d p95 %d max %d\n", j+2, method, d, n, pct(n-d, n), pct(fit, nt), pp(50), pp(95), pp(100))
				}
				for _, h := range [][]int{x.Groups[:], x.Tiles[:]} {
					for k, n := range h {
						if n > 0 {
							fmt.Fprintf(z, "%s,%s,%d,%s,%d,%d,%d\n", scope, key, j+2, method, len(h)-1, k, n)
						}
					}
				}
			}
		}
	}
	var all methodStats
	var layers [q.L]methodStats
	roles := map[string]*methodStats{}
	var order []string
	count := 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		count++
		must(t.Cols%128 == 0, "row alignment")
		var h hist16
		// The histogram is invariant to the VC4 permutation.
		for _, x := range b[t.Off:][:t.Rows*t.Cols/2] {
			h[x&15]++
			h[x>>4]++
		}
		top := h.top()
		var one methodStats
		blocks(b, t, func(row, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			back := make([]byte, len(raw))
			storeCodes(back, a, m, k)
			must(slices.Equal(raw, back), "wrong nibble order")
			one.add(a, top)
		})
		emit("matrix", t.Key, &one)
		if l := layer(t); l >= 0 {
			layers[l].merge(&one)
		}
		r := role(t)
		if roles[r] == nil {
			roles[r] = &methodStats{}
			order = append(order, r)
		}
		roles[r].merge(&one)
		all.merge(&one)
	}
	must(count == 169, "matrix count")
	for i := range layers {
		emit("layer", strconv.Itoa(i), &layers[i])
	}
	for _, r := range order {
		emit("role", r, roles[r])
	}
	emit("all", "QW41", &all)
	check(w.Flush())
	check(z.Flush())
	check(summary.Close())
	check(dist.Close())
}
