package replay

import (
	"fmt"
	"slices"
)

type world struct {
	people, colors []int
	swaps          [][2]int
	final          [12]int
	held           bool
}

func (r *stream) sample(pool []int, k int) []int {
	a := slices.Clone(pool)
	out := make([]int, k)
	for i := range k {
		j := r.below(len(a) - i)
		out[i] = a[j]
		a[j] = a[len(a)-i-1]
	}
	return out
}
func worlds(n, k int) []world {
	require(n >= 3 && n <= 6 && k >= 0 && k <= 1000, "bad grid")
	rng := seeded(91000 + 100*n + k)
	result := make([]world, 240)
	for i := range result {
		w := &result[i]
		ps := rng.sample([]int{0, 1, 2, 3, 4, 5}, n-1)
		for j := range ps {
			ps[j] = 2*ps[j] + rng.below(2)
		}
		ps = append(ps, ps[0]^1)
		for j := n - 1; j > 0; j-- {
			h := rng.below(j + 1)
			ps[h], ps[j] = ps[j], ps[h]
		}
		w.people = ps
		w.colors = rng.sample([]int{12, 13, 14, 15, 16, 17}, n)
		for j, x := range ps {
			w.final[x] = w.colors[j]
		}
		for range k {
			x := rng.below(n)
			y := rng.below(n - 1)
			if x == y {
				y = n - 1
			}
			a, b := ps[x], ps[y]
			w.swaps = append(w.swaps, [2]int{a, b})
			w.held = w.held || a/2 == b/2
			w.final[a], w.final[b] = w.final[b], w.final[a]
		}
	}
	return result
}
func swap(a, b, q int) int {
	if q == a {
		return b
	}
	if q == b {
		return a
	}
	return q
}

type lookup [12][18][12]int

func readLookup(key string) (*lookup, [2]int) {
	t := new(lookup)
	var good [2]int
	rows := file[[][]int]("ja/multi/" + key + ".json")
	seen := map[[3]int]bool{}
	for _, r := range rows {
		require(len(r) == 4, "lookup length")
		a, b, q, y := r[0], r[1], r[2], r[3]
		idx := [3]int{a, b, q}
		require(a >= 0 && a < 12 && b >= 0 && b < 18 && a != b && q >= 0 && q < 12 && !seen[idx] && y >= 0 && y < 24, "bad transition %v", r)
		seen[idx] = true
		t[a][b][q] = y
		good[bit(b >= 12)] += bit(y == swap(a, b, q))
	}
	require(len(seen) == 2448, "incomplete table %s", key)
	return t, good
}
func (p *report) swaps() {
	grid := map[string][]world{}
	tables := map[string]*lookup{}
	checks := map[string][2]int{}
	cache := map[string]map[string][]int{}
	for _, name := range []string{"direct", "step", "rotate", "long", "recurrent"} {
		path, count := "multi/"+name, 144
		if name == "long" {
			count = 36
		}
		if name == "recurrent" {
			path = "recurrent/results"
			count = 81
		}
		for _, r := range table(path, count) {
			exp, mode, tag, seed, col := "multi", r["mode"], r["model"], r["seed"], "n"
			if name == "recurrent" {
				exp, mode, tag, col = "recurrent", "recurrent", "wm", "people"
			}
			n, k := r.i(col), r.i("swaps")
			key := fmt.Sprintf("%d_%d", n, k)
			if grid[key] == nil {
				grid[key] = worlds(n, k)
			}
			id := mode + "_" + tag + "_" + seed
			var pred []int
			t := tables[id]
			if mode == "direct" || mode == "recurrent" {
				src := "multi/" + id
				if mode == "recurrent" {
					src = "recurrent/result_" + seed
				}
				if cache[src] == nil {
					cache[src] = obs[map[string][]int](p, src)
				}
				pred = cache[src][key]
				require(len(pred) == 240*n, "bad count %s %s", id, key)
			} else {
				if t == nil {
					tables[id], checks[id] = readLookup(id)
					t = tables[id]
				}
				if name != "long" {
					r.eq("transition1584", checks[id][0])
					r.eq("lookup864", checks[id][1])
				}
			}
			var hits, perfect, hard, hh, held, hc, ignore int
			for i, w := range grid[key] {
				all := true
				for j, q := range w.people {
					gold := w.final[q]
					state, actual, moves := q, q, 0
					for h := k - 1; h >= 0; h-- {
						a, b := w.swaps[h][0], w.swaps[h][1]
						next := swap(a, b, actual)
						moves += bit(next != actual)
						actual = next
						if t != nil && state < 12 {
							state = t[a][b][state]
							if state >= 12 {
								state = 24
							}
						}
					}
					require(w.colors[slices.Index(w.people, actual)] == gold, "reverse label mismatch")
					if t == nil {
						state = pred[i*n+j]
					} else {
						for h, a := range w.people {
							if state >= 12 {
								break
							}
							state = t[a][w.colors[h]][state]
						}
					}
					ok := state == gold
					all = all && ok
					hits += bit(ok)
					difficult := moves >= 2 && actual != q
					hard += bit(difficult)
					hh += bit(difficult && ok)
					held += bit(w.held)
					hc += bit(w.held && ok)
					ignore += bit(w.colors[j] == gold)
				}
				perfect += bit(all)
			}
			r.eq("correct", hits)
			r.eq("questions", n*240)
			r.eq("perfect240", perfect)
			if r["hard_n"] != "" {
				r.eq("hard_n", hard)
				r.eq("hard_correct", hh)
				r.eq("held_swap_n", held)
				r.eq("held_swap_correct", hc)
				r.eq("ignore_swaps", ignore)
			}
			model, cond := mode+" · "+tag, fmt.Sprintf("%d人・%d回", n, k)
			p.add(exp, "最終色", cond, model, seed, hits, n*240, rescored)
			p.add(exp, "全員正解", cond, model, seed, perfect, 240, rescored)
			if hard > 0 {
				p.add(exp, "難問", cond, model, seed, hh, hard, rescored)
			}
			if held > 0 {
				p.add(exp, "未知ペア直接交換", cond, model, seed, hc, held, rescored)
			}
			if mode == "direct" && tag == "tf" && seed == "41" {
				p.add(exp, "最終色", cond, "交換無視", "", ignore, n*240, rescored)
			}
		}
	}
	for _, r := range table("multi/trace", 6) {
		ys := obs[[][]int](p, "multi/trace_"+r["model"]+"_"+r["seed"])
		require(len(ys) == 720, "bad trace")
		var hits [3]int
		for i, w := range grid["3_2"] {
			for j, q := range w.people {
				x := swap(w.swaps[1][0], w.swaps[1][1], q)
				y := swap(w.swaps[0][0], w.swaps[0][1], x)
				for h, v := range []int{x, y, w.final[q]} {
					hits[h] += bit(ys[3*i+j][h] == v)
				}
			}
		}
		for i, key := range []string{"first", "second", "color"} {
			r.eq(key, hits[i])
			p.add("multi", "中間回答", key, r["model"], r["seed"], hits[i], 720, rescored)
		}
		p.add("multi", "最終色", "3人・2回", "trace · "+r["model"], r["seed"], hits[2], 720, rescored)
	}
	for _, r := range table("recurrent/controls", 9) {
		for _, key := range []string{"forward", "symmetric", "reverse", "no_composition", "unit_scale"} {
			p.add("recurrent", "対照", r["people"]+"人・"+r["swaps"]+"回", key, r["seed"], r.i(key), r.i("questions"), saved)
		}
	}
	for _, r := range table("recurrent/order", 9) {
		for _, k := range []string{"both_correct", "changed"} {
			p.add("recurrent", "順番変更", k, r["condition"], r["seed"], r.i(k), r.i("pairs"), saved)
		}
	}
}

// SwapRows returns the full input and answer for each person in each test world.
func SwapRows(n, k int) [][]int {
	var rows [][]int
	for _, w := range worlds(n, k) {
		var prefix []int
		for i, p := range w.people {
			prefix = append(prefix, p, w.colors[i])
		}
		for _, s := range w.swaps {
			prefix = append(prefix, s[:]...)
		}
		for _, p := range w.people {
			rows = append(rows, append(slices.Clone(prefix), 18, p, w.final[p]))
		}
	}
	return rows
}
