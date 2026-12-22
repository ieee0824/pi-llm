//go:build sarafm

package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
)

// Costs are the actual rANS frames, not parameter counts. A choice can be
// more expensive at a larger width if the tile leaves a short tail.
type option struct {
	g, size int
	loss    float64
}
type decision struct {
	keys []string
	opts []option
}

func candidates(l library, keys []string, j int, loss func(int) float64) decision {
	d := decision{keys: keys}
	if j >= 0 {
		require(len(keys) == 1, "tile grouping")
		d.keys = []string{bucket(keys[0], j)}
	}
	for _, g := range choices {
		n := 0
		for _, key := range keys {
			n += l.cost(key, j, g)
		}
		s := loss(g)
		require(s >= 0 && !math.IsInf(s, 0), "bad loss %v %d %g", keys, g, s)
		d.opts = append(d.opts, option{g, n, s})
	}
	return d
}
func choose(d []decision, extra int) plan {
	// Round each cost increment up to 512 B. This only underuses the budget.
	// Reclaim the slack using feasible one-change improvements in exact bytes.
	const step = 512
	base := 0
	low := make([]int, len(d))
	for i, u := range d {
		lo := u.opts[0].size
		for _, o := range u.opts {
			lo = min(lo, o.size)
		}
		base += lo
		low[i] = lo
	}
	require(base <= extra, "no feasible plan, minimum=%d extra=%d", base, extra)
	limit := (extra - base) / step
	prev, next := make([]float64, limit+1), make([]float64, limit+1)
	where := make([][]uint8, len(d))
	for i, u := range d {
		where[i] = make([]uint8, limit+1)
		for x := range next {
			next[x] = math.Inf(1)
		}
		for j, o := range u.opts {
			cost := (o.size - low[i] + step - 1) / step
			for k := cost; k <= limit; k++ {
				if v := prev[k-cost] + o.loss; v < next[k] {
					next[k] = v
					where[i][k] = uint8(j)
				}
			}
		}
		prev, next = next, prev
	}
	ix := make([]int, len(d))
	free := extra
	for i := len(d) - 1; i >= 0; i-- {
		ix[i] = int(where[i][limit])
		o := d[i].opts[ix[i]]
		limit -= (o.size - low[i] + step - 1) / step
		free -= o.size
	}
	require(free >= 0, "rounded cost overflow")
	for {
		best, bi, bj := 0., -1, -1
		for i, u := range d {
			o := u.opts[ix[i]]
			for j, v := range u.opts {
				if v.size-o.size <= free && o.loss-v.loss > best {
					best, bi, bj = o.loss-v.loss, i, j
				}
			}
		}
		if bi < 0 {
			break
		}
		free += d[bi].opts[ix[bi]].size - d[bi].opts[bj].size
		ix[bi] = bj
	}
	p := plan{}
	for i, u := range d {
		for _, key := range u.keys {
			_, ok := p[key]
			require(!ok, "repeated %s", key)
			p[key] = u.opts[ix[i]].g
		}
	}
	return p
}
func (l library) overhead() int {
	a := l[512]
	sum := len(headerBytes(a.hdr))
	for _, list := range a.frames {
		for _, s := range list {
			sum += 6
			if s.g == 0 {
				sum += s.size
			}
		}
	}
	return sum
}
func csvRows(file string) [][]string {
	f, e := os.Open(file)
	check(e)
	defer f.Close()
	rows, e := csv.NewReader(f).ReadAll()
	check(e)
	return rows[1:]
}
func iOf(s string) int     { n, e := strconv.Atoi(s); check(e); return n }
func fOf(s string) float64 { n, e := strconv.ParseFloat(s, 64); check(e); return n }

type scoreSet map[[2]int][]float64

func readProbe() scoreSet {
	table := scoreSet{}
	for _, r := range csvRows(path("probe.csv")) {
		k := [2]int{iOf(r[0]), iOf(r[1])}
		for _, v := range r[3:] {
			table[k] = append(table[k], fOf(v))
		}
	}
	require(len(table) == 26*len(choices), "expected complete probe")
	return table
}
func simpleControl(lib library) plan {
	// No sensitivity data: alternate early and late blocks at regular spacings.
	p := plan{"*": 512}
	for _, g := range []int{256, 128, 64, 32} {
		for j := range 24 {
			l := (j * 13) % 24
			keys := layerKeys(l)
			old := 512
			if v, ok := p[keys[0]]; ok {
				old = v
			}
			for _, k := range keys {
				p[k] = g
			}
			if lib.size(p) > budget {
				for _, k := range keys {
					p[k] = old
				}
			}
		}
	}
	return p
}
func decisions(lib library, t scoreSet, kind string, split bool) []decision {
	var ds []decision
	for l := -1; l <= 24; l++ {
		keys := layerKeys(l)
		get := func(g int) []float64 { return t[[2]int{l, g}] }
		if len(keys) == 1 && split {
			ds = append(ds, vocabOptions(lib, t, l)...)
			continue
		}
		if len(keys) == 1 || kind == "block" || kind == "weight" {
			ds = append(ds, candidates(lib, keys, -1, func(g int) float64 {
				v := get(g)
				if kind == "weight" {
					return v[3] / max(get(512)[3], 1e-18)
				}
				return v[0]
			}))
			continue
		}
		// Layer-local estimates used only for candidate generation. The whole
		// combination is measured separately, including interactions.
		var tot [7]float64
		for _, g := range choices {
			for j, v := range get(g)[4:] {
				tot[j] += v
			}
		}
		var sum float64
		for _, v := range tot {
			sum += v
		}
		for j, key := range keys {
			ds = append(ds, candidates(lib, []string{key}, -1, func(g int) float64 {
				v := get(g)
				// Blend the local change and a uniform share to avoid starving a
				// projection when a few activations dominate squared residual errors.
				share := .75*tot[j]/sum + .25/7
				slope := v[4+j] / max(get(512)[4+j], 1e-24)
				switch kind {
				case "local":
					return share * get(512)[0] * math.Sqrt(max(1e-12, slope)*v[0]/get(512)[0])
				case "direct", "smoothed":
					return matrixCost(kind, l, j, g, slope, v[0]/get(512)[0])
				case "exact", "blend":
					s := exact[[3]int{l, j, g}]
					if kind == "blend" {
						base := exact[[3]int{l, j, 512}]
						s = math.Sqrt(s * base * v[0] / get(512)[0])
					}
					return s
				default:
					panic(kind)
				}
			}))
		}
	}
	return ds
}
func recorded(name string) plan {
	var p plan
	b, e := os.ReadFile(path("plans", name+".json"))
	check(e)
	check(json.Unmarshal(b, &p))
	return p
}
func publish(lib library, name string, p plan) {
	file := path("plans", name)
	check(os.MkdirAll(filepath.Dir(file), 0755))
	bytesUsed := lib.size(p)
	require(bytesUsed <= budget, "budget")
	var b bytes.Buffer
	fmt.Fprintln(&b, "layer,matrix,tile,group,bytes")
	for l := -1; l <= 24; l++ {
		for _, key := range layerKeys(l) {
			for i := range lib[512].frames[key] {
				g := p.width(key, i)
				require(slices.Contains(choices, g), "bad group %s", key)
				fmt.Fprintf(&b, "%d,%s,%d,%d,%d\n", l, key, i, g, lib.cost(key, i, g))
			}
		}
	}
	j, e := json.MarshalIndent(p, "", "  ")
	check(e)
	check(os.WriteFile(file+".json", append(j, '\n'), 0644))
	check(os.WriteFile(file+".csv", b.Bytes(), 0644))
	fmt.Printf("plan=%s bytes=%d remaining=%d\n", name, bytesUsed, budget-bytesUsed)
}
func allocate(names []string) {
	lib := sources()
	defer lib.close()
	t := readProbe()
	for _, name := range names {
		if name == "control" {
			publish(lib, name, simpleControl(lib))
			continue
		}
		p := resolve(lib, t, name, budget)
		publish(lib, name, p)
	}
}
func init() {
	actions["allocate"] = allocate
	actions["write"] = func(args []string) {
		lib := sources()
		defer lib.close()
		for _, name := range args {
			p := recorded(name)
			sum := lib.write(path(name+".sfm"), p)
			fmt.Printf("%s,%d,%s\n", name, lib.size(p), sum)
		}
	}
}
