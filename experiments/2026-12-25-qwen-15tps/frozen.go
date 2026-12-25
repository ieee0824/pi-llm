//go:build qwenstudy

package main

import "fmt"

// With frozen first decisions, a miss must still pay for a pair. The
// second word and the decision to try it are both perfect in this bound.
func perfectFollow(row []int, a, b, c int) (int, int) {
	var best, base [4]int
	for j := len(row) - 1; j >= 0; j-- {
		p, u := a+best[1], a+base[1]
		if row[j] != 0 && j+1 < len(row) {
			p, u = b+best[1], b+base[1]
			if row[j] == 1 {
				p, u = b+best[2], b+base[2]
				if j+2 < len(row) {
					p = min(p, c+best[3])
				}
			}
		}
		best[3], best[2], best[1] = best[2], best[1], p
		base[2], base[1] = base[1], u
	}
	return base[1], best[1]
}

func frozenBound() {
	net, blob := proposalEval("broad6-top2-more-8-512")
	wire := read(studyDir + "/assets/route.bin")
	var sets [5][][]int
	for i, part := range testGroups() {
		for _, s := range part {
			var row []int
			for _, e := range routeRows(&net, nil, blob, s, 3) {
				id := choosePrice(e.proposals, wire)
				v := 0
				if id >= 0 {
					v = -1
					if id == e.expected {
						v = 1
					}
				}
				row = append(row, v)
			}
			j := max(0, i-1)
			sets[j] = append(sets[j], row)
			if j >= 2 {
				sets[4] = append(sets[4], row)
			}
		}
	}
	for i, set := range sets {
		for _, price := range [][3]int{{singleUS, hitUS, 218354}, {100000, 130000, 193000}, {100000, 130000, 160000}} {
			n, cost, mincost := 0, 0, 0
			for _, row := range set {
				a, b := perfectFollow(row, price[0], price[1], price[2])
				n += len(row)
				cost += a
				mincost += b
			}
			if mincost > cost {
				panic("bad bound")
			}
			fmt.Printf("%-6s n=%d %d/%d/%d fixed=%.4f perfectNext=%.4f gain=%.3f%%\n", []string{"dev5", "LRU512", "valid", "broad6", "sum"}[i], n, price[0], price[1], price[2], float64(n)*1e6/float64(cost), float64(n)*1e6/float64(mincost), 100*(float64(cost)/float64(mincost)-1))
		}
	}
}
