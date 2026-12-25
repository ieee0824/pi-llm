//go:build qwenstudy

// Calibrate the decision to speculate, not the frozen Qwen or draft.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

const (
	singleUS    = 106161
	hitUS       = 140293
	rejectionUS = 139966
	saving      = singleUS*2 - hitUS
	premium     = rejectionUS - singleUS
	gainOut     = "build/qwen-15tps"
)

func possible(e routeEvent) bool {
	for _, v := range e.proposals {
		if v.id == e.expected {
			return true
		}
	}
	return false
}

// The part downstream of a potential pair is visible during calibration
// only. If an equally valuable pair is available immediately after this
// one, passing now incurs no regret. Check the shortcut against full DP.
func future(rows []routeEvent) []bool {
	n := len(rows)
	available := make([]bool, n+1)
	cost := make([]int, n+2)
	for i := n - 1; i >= 0; i-- {
		cost[i] = singleUS + cost[i+1]
		if i+1 < n && possible(rows[i]) {
			available[i] = !available[i+1]
			cost[i] = min(cost[i], hitUS+cost[i+2])
		}
		diff := singleUS + cost[i+1] - cost[i]
		if (available[i] && diff != saving) || (!available[i] && diff != 0) {
			panic("inconsistent dynamic program")
		}
	}
	return available[1:]
}

func calibration(rows [][]routeEvent, style int) []byte {
	// Duplicate rows to give half-weight to a positive label without
	// any randomized sampling. Scale the same regularizer accordingly.
	cost := float64(saving) / premium
	if style == 0 {
		cost = 1
	}
	var train []screenDatum
	for _, sequence := range rows {
		next := future(sequence)
		for i, e := range sequence {
			for _, c := range e.proposals {
				ok := c.id == e.expected
				count := 2
				if ok && next[i] && style >= 2 {
					count = style - 2
				}
				for range count {
					train = append(train, screenDatum{c.f, ok, false})
				}
			}
		}
	}
	use := make([]int, 21)
	for j := range use {
		use[j] = j
	}
	f := weightedRisk(train, use, .6, cost)
	var b []byte
	for _, v := range f.W {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			panic("fit")
		}
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
	}
	return b
}

type latency struct{ units, hits, miss, singles int }

func (a latency) us() int { return hitUS*a.hits + rejectionUS*a.miss + singleUS*a.singles }
func (a latency) log(label string) {
	if a.hits*2+a.miss+a.singles != a.units || a.units < 1 {
		panic("count")
	}
	fmt.Printf("%-9s n=%5d pair=%4d miss=%4d single=%4d time_ms=%10.3f tps=%.5f\n",
		label, a.units, a.hits, a.miss, a.singles, float64(a.us())/1000, float64(a.units)*1e6/float64(a.us()))
}

func choosePrice(proposals []nextChoice, wire []byte) int {
	// Same FP32 summation and tie-breaking rule as the firmware.
	best := float32(0)
	chosen := -1
	for _, p := range proposals {
		sum := math.Float32frombits(binary.LittleEndian.Uint32(wire))
		for i, x := range p.f {
			w := math.Float32frombits(binary.LittleEndian.Uint32(wire[(i+1)*4:]))
			sum += float32(x * w)
		}
		if sum > best {
			best, chosen = sum, p.id
		}
	}
	return chosen
}

func (a *latency) evaluate(rows []routeEvent, wire []byte) {
	a.units += len(rows)
	for i := 0; i < len(rows); i++ {
		e := rows[i]
		id := -1
		if i+1 < len(rows) {
			if wire == nil {
				// Optimistic comparison only. Take the leftmost matching
				// edge, which maximizes cardinality in a path of equal costs.
				if possible(e) {
					id = e.expected
				}
			} else {
				id = choosePrice(e.proposals, wire)
			}
		}
		switch {
		case id < 0:
			a.singles++
		case id != e.expected:
			a.miss++
		default:
			a.hits++
			i++
		}
	}
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--mac-check" {
		macConfirm()
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--hint" {
		causalStudy(true)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--hint-train" {
		trainFollow()
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--frozen" {
		frozenBound()
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--causal" {
		causalStudy(false)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--depth" {
		depthPrices()
		return
	}
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: schedule [--depth|--causal|--frozen|--hint-train|--hint|--mac-check]")
		os.Exit(2)
	}
	net, blob := proposalEval("broad6-top2-more-8-512")
	collect := func(s []sample) [][]routeEvent {
		var out [][]routeEvent
		for _, r := range s {
			out = append(out, routeRows(&net, nil, blob, r, 3))
		}
		return out
	}
	var training [][]routeEvent
	for j := range 4 {
		var set []sample
		load(routeShard(j), &set)
		training = append(training, collect(set)...)
	}
	fmt.Printf("training answers=%d single=%d hit=%d miss=%d us\n", len(training), singleUS, hitUS, rejectionUS)
	sets := testGroups()
	dev := append(append([]sample{}, sets[0]...), sets[1]...)
	groups := [][][]routeEvent{collect(dev), collect(sets[2]), collect(sets[3]), collect(sets[4])}
	names := []string{"dev5", "LRU512", "valid", "broad6"}
	for style := 0; style <= 4; style++ {
		var wire []byte
		if style == 4 {
			fmt.Println("perfect selection among causal proposals (oracle)")
		} else {
			wire = calibration(training, style)
			if style == 0 {
				base := read(studyDir + "/assets/route.bin")
				fmt.Printf("refit identical=%t; use frozen L0\n", bytes.Equal(base, wire))
				wire = base
			}
			fmt.Printf("L%d bytes=%d sha256=%x\n", style, len(wire), sha256.Sum256(wire))
			check(os.WriteFile(fmt.Sprintf("%s/route-L%d.bin", gainOut, style), wire, 0644))
		}
		var both latency
		for i, set := range groups {
			var group latency
			for _, rows := range set {
				group.evaluate(rows, wire)
				if i >= 2 {
					both.evaluate(rows, wire)
				}
			}
			group.log(names[i])
		}
		both.log("sum")
	}
}
