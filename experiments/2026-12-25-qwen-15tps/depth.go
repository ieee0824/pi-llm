//go:build qwenstudy

// The only use of future IDs is to measure candidate recall and compute
// an offline shortest path. No timetable or test sequence goes to the Pi.
package main

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
)

type spanChoice struct {
	pair  bool
	depth int
}
type spanBill struct{ single, pair, three int }

func (b spanBill) count() int           { return b.single + 2*b.pair + 3*b.three }
func (b spanBill) cost(a, d, t int) int { return b.single*a + b.pair*d + b.three*t }

const (
	noThird = iota
	byCopy
	byOne
	byFour
	bySixteen
	freeSecond
	freeBoth
	nStyles
)

func pathFor(row []spanChoice, style, a, b, t int) spanBill {
	// Minimise elapsed time. On ties prefer the shorter lookahead.
	var next [4]spanBill
	for i := len(row) - 1; i >= 0; i-- {
		n := next[1]
		n.single++
		if i+1 < len(row) && (row[i].pair || style == freeBoth) {
			p := next[2]
			p.pair++
			if p.cost(a, b, t) < n.cost(a, b, t) {
				n = p
			}
			if i+2 < len(row) && row[i].depth <= style {
				z := next[3]
				z.three++
				if z.cost(a, b, t) < n.cost(a, b, t) {
					n = z
				}
			}
		}
		next[3], next[2], next[1] = next[2], next[1], n
	}
	if next[1].count() != len(row) {
		panic("path length")
	}
	return next[1]
}
func billFor(rows [][]spanChoice, style, a, b, t int) spanBill {
	total := spanBill{}
	for _, row := range rows {
		x := pathFor(row, style, a, b, t)
		total.single += x.single
		total.pair += x.pair
		total.three += x.three
	}
	return total
}
func cheapest(rows [][]spanChoice, style, a, b int) int {
	// First time too slow. Negative if even zero-time triples would fail.
	p := billFor(rows, style, a, b, 3*a)
	if p.cost(a, b, 3*a)*15 <= p.count()*1_000_000 {
		return -2
	} // pairs alone suffice
	return sort.Search(3*a+1, func(t int) bool {
		p := billFor(rows, style, a, b, t)
		return p.cost(a, b, t)*15 > p.count()*1_000_000
	}) - 1
}

func phraseCounts() map[int][]int {
	all := make(map[int]map[int]int)
	var n int
	for i := range 4 {
		var train []sample
		load(routeShard(i), &train)
		for _, s := range train {
			ids := s.IDs[len(s.IDs)-s.Tail:]
			for j := 1; j < len(ids); j++ {
				first, second := ids[j-1], ids[j]
				if all[first] == nil {
					all[first] = map[int]int{}
				}
				all[first][second]++
				n++
			}
		}
	}
	next := make(map[int][]int)
	for key, counts := range all {
		var ids []int
		for id := range counts {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(a, b int) int {
			if counts[b] != counts[a] {
				return cmp.Compare(counts[b], counts[a])
			}
			return a - b
		})
		next[key] = ids[:min(16, len(ids))]
	}
	fmt.Printf("training pairs=%d firstIDs=%d\n", n, len(next))
	return next
}

func canContinue(keys map[int][]int, pre []int, a, b int) int {
	// Only history and the offline training dictionary form candidates.
	// a,b are used to ask whether that particular path is present.
	for j := 1; j < len(pre); j++ {
		if pre[j-1] == a && pre[j] == b {
			return byCopy
		}
	}
	switch i := slices.Index(keys[a], b); {
	case i == 0:
		return byOne
	case i > 0 && i < 4:
		return byFour
	case i >= 4:
		return bySixteen
	default:
		return freeSecond
	}
}

func verifyPaths() {
	// Brute force all segmentations for short records, including edges.
	for n := 1; n <= 7; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			row := make([]spanChoice, n)
			for i := range row {
				row[i] = spanChoice{mask>>i&1 != 0, byFour}
			}
			for _, style := range []int{noThird, byFour, freeBoth} {
				for _, t := range []int{91, 160, 218, 304} {
					var rec func(int) int
					rec = func(i int) int {
						if i == n {
							return 0
						}
						p := 100 + rec(i+1)
						if i+2 <= n && (row[i].pair || style == freeBoth) {
							p = min(p, 130+rec(i+2))
							if i+3 <= n && style >= byFour {
								p = min(p, t+rec(i+3))
							}
						}
						return p
					}
					if rec(0) != pathFor(row, style, 100, 130, t).cost(100, 130, t) {
						panic("failed exhaustive check")
					}
				}
			}
		}
	}
}

func depthPrices() {
	verifyPaths()
	fmt.Println("ideal oracle. times in us. old=106161/140293/218354 assume=100000/130000/160000. (single,pair,triple). max3_us under assume: -1 impossible, -2 pairs enough")
	keys := phraseCounts()
	net, blob := proposalEval("broad6-top2-more-8-512")
	sets := testGroups()
	names := []string{"dev5", "LRU512", "valid", "broad6", "sum"}
	var groups [5][][]spanChoice
	for i, g := range sets {
		for _, s := range g {
			events := routeRows(&net, nil, blob, s, 3)
			rows := make([]spanChoice, len(events))
			for j, e := range events {
				c := spanChoice{pair: possible(e), depth: freeBoth}
				if j+2 < len(rows) && c.pair {
					pre := s.IDs[:len(s.IDs)-s.Tail+j+1]
					c.depth = canContinue(keys, pre, e.expected, events[j+1].expected)
				}
				rows[j] = c
			}
			idx := max(0, i-1)
			groups[idx] = append(groups[idx], rows)
			if idx >= 2 {
				groups[4] = append(groups[4], rows)
			}
		}
	}
	for i, g := range groups {
		total := 0
		for _, row := range g {
			total += len(row)
		}
		if total != []int{263, 511, 6234, 7247, 13481}[i] {
			panic("length")
		}
		fmt.Printf("%s n=%d\n", names[i], total)
		last := [2]int{1 << 60, 1 << 60}
		for style, name := range []string{"pairOnly", "copy", "copy+1", "copy+4", "copy+16", "perfect2", "perfect12"} {
			fmt.Printf("%-10s ", name)
			for z, price := range [][3]int{{singleUS, hitUS, 218354}, {100000, 130000, 160000}} {
				a, b, t := price[0], price[1], price[2]
				p := billFor(g, style, a, b, t)
				us := p.cost(a, b, t)
				if us > last[z] || p.count() != total {
					panic("nonmonotone")
				}
				last[z] = us
				fmt.Printf(" %s=(%d,%d,%d) %.4f", []string{"old", "assume"}[z], p.single, p.pair, p.three, float64(total)*1e6/float64(us))
			}
			fmt.Printf(" max3_us=%d\n", cheapest(g, style, 100000, 130000))
		}
	}
}
