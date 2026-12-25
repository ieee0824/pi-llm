//go:build ignore

// A deliberately simple FIFO sensitivity check. Count the inserted issue
// slots when each independent request has the same fixed delay. This does
// not predict how many memory transactions miss, or at what latency.
package qpu

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

var req, ret []int
var depth, peak int

func port(i int) int {
	if depth == 4 {
		return 0
	}
	if depth == 5 {
		if i%5 == 4 {
			return 1
		}
		return 0
	}
	return i & 1
}
func collectRequest(p int) {
	if port(len(req)) != p {
		panic("unexpected issue port")
	}
	req = append(req, count.steps)
	peak = max(peak, len(req)-len(ret))
}
func collectLoad(p int) {
	if port(len(ret)) != p {
		panic("non-FIFO response")
	}
	ret = append(ret, count.steps)
}

func simulate(steps, latency int, issued, loaded []int) (total, stalls int) {
	if len(issued) != len(loaded) {
		panic("unpaired TMU")
	}
	// Requests are in program order. Delays in earlier loads move all
	// subsequent events. Store the actual time of each outstanding request.
	issuedCount := 0
	var queue [8]int
	for i, op := range loaded {
		for issuedCount < len(issued) && issued[issuedCount] <= op {
			if issuedCount-i >= len(queue) {
				panic("queue over 8")
			}
			queue[issuedCount%len(queue)] = issued[issuedCount] + stalls
			issuedCount++
		}
		if issuedCount <= i || op > steps {
			panic("load before request")
		}
		ready := queue[i%len(queue)] + latency
		if ready > op+stalls {
			stalls = ready - op
		}
	}
	return steps + stalls, stalls
}
func TestDelay(t *testing.T) {
	if total, stall := simulate(10, 6, []int{1, 2, 8}, []int{3, 6, 10}); total != 18 || stall != 8 {
		t.Fatal(total, stall)
	}
	p := readPayload(t)
	fmt.Println("DELAY\twidth\tprogram\tlatency_issue_slots\tissues\tstalled_slots\tcost\tmin_age\tmax_age\twait_free_pct")
	for n := 1; n <= 2; n++ {
		type result struct{ base, added, minAge, maxAge, count, hidden int }
		modes := []mode{{name: []string{"flow1", "issue2"}[n-1]}, {name: fmt.Sprintf("run%d", n), prepared: true}}
		variants := os.Getenv("FFN_LATENCY_PROGRAMS")
		if variants == "" {
			variants = "cont,hoist,even,ring6,ring8,byte,ahead"
		}
		for _, prefix := range strings.Split(variants, ",") {
			if prefix == "ahead" && n == 2 {
				continue
			} // Unchanged byte2.
			modes = append(modes, candidate(prefix, n))
		}
		for _, m := range modes {
			m.code = program(t, "gemv4qwen"+m.name)
			var stats [17]result
			for part := range 3 {
				w := p.matrix(0, part)
				f := fixture(p.b, w, w.Rows/768*768, 0, n, p.x[0][part], m.prepared, false, m.contiguous, false, false)
				depth, peak = 4, 0
				if strings.HasPrefix(m.name, "braid") || strings.HasPrefix(m.name, "penta") {
					depth = 5
				}
				if strings.HasPrefix(m.name, "ring6") || m.name == "byte2" {
					depth = 6
				}
				if strings.HasPrefix(m.name, "ring8") || m.name == "byte1" || m.name == "ahead1" {
					depth = 8
				}
				req, ret = req[:0], ret[:0]
				_, c := executeRow(t, f, m, 0)
				if peak != depth || c.tmu != len(req) || len(ret) != len(req) {
					t.Fatal("event collection", m.name, len(req), len(ret), c.tmu, peak, depth)
				}
				for i := range stats {
					d := &stats[i]
					latency := 8 * i
					cost, stall := simulate(c.steps, latency, req, ret)
					if cost != c.steps+stall {
						t.Fatal("times do not add up")
					}
					d.base += 24 * c.steps
					d.added += 24 * stall
					for j, k := range req {
						a := ret[j] - k
						if d.count == 0 || a < d.minAge {
							d.minAge = a
						}
						d.maxAge = max(d.maxAge, a)
						d.count++
						if a >= latency {
							d.hidden++
						}
					}
				}
			}
			for i, d := range stats {
				if d.count*24 != 234240 || d.minAge < 1 || i == 0 && d.added != 0 || i > 0 && d.added < stats[i-1].added {
					t.Fatalf("invalid trace: %+v", d)
				}
				fmt.Printf("DELAY\t%d\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\n", n, m.name, 8*i, d.base, d.added, d.base+d.added, d.minAge, d.maxAge, 100*float64(d.hidden)/float64(d.count))
			}
		}
	}
}
