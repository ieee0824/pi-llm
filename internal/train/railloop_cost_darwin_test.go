//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Pure Go incremental decoder. No sampling or text conversion is timed.
// At each position compute all logits but feed the same next symbol to
// every plan, irrespective of the predicted symbol.
func loopIncremental(m *model, c pixelCodec, seq []symbol) (float64, int, []float32) {
	d := decoder(m, c)
	tr := &tape{eval: true}
	var logits []float32
	for _, z := range seq[:128] {
		d.push(z)
	}
	start := time.Now()
	for _, z := range seq[128:256] {
		logits = tr.linear(m.emb, d.push(z)).x
	}
	elapsed := float64(time.Since(start).Nanoseconds()) / 1e6 / 128
	// Count the logical KV values excluding the fixed boundary. Some
	// snapshots alias Go backing slices. This is not heap or RSS usage.
	size := 0
	for _, pass := range d.cache {
		for _, sweep := range pass {
			for _, stream := range sweep {
				if len(stream) != 257 {
					panic("wrong cache length")
				}
				for _, v := range stream[1:] {
					size += len(v.k.x) + len(v.v.x)
				}
			}
		}
	}
	return elapsed, size * 4 / 1024, logits
}

func TestRailLoopCost(t *testing.T) {
	if os.Getenv("LOOP_COST") != "1" {
		t.Skip("LOOP_COST=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(loopRoot, 0755))
	m, c := railLoad(t)
	g := loopDevice(t)
	input := c.encode(railDiary + railDiary + "。")
	if len(input) != 257 {
		t.Fatal(len(input))
	}
	seq := [][]symbol{input}
	var raw, summary strings.Builder
	fmt.Fprintln(&raw, "plan,round,metal_256_ms,go_token_ms,kv_logical_kib,metal_arena_mib,max_logit_delta")
	fmt.Fprintln(&summary, "plan,median_metal_256_ms,median_go_token_ms,kv_logical_kib,metal_arena_mib")
	type result struct {
		ms, tokenMS []float64
		kib         int
		arena       float64
	}
	runs := map[string]*result{}
	plans := []string{"W1", "W2", "M2", "W3"}
	for round := range 8 {
		for j := range plans {
			plan := plans[(round+j)%len(plans)]
			c.Loop = pixelLoop(plan)
			if plan == "W1" {
				c.Loop = ""
			}
			_, err := g.pixelBatch(m, c, seq, false)
			mustWiki(err)
			// Discard the first call after rebuilding the graph.
			var ms []float64
			for range 3 {
				start := time.Now()
				_, err = g.pixelBatch(m, c, seq, false)
				ms = append(ms, float64(time.Since(start).Nanoseconds())/1e6)
				mustWiki(err)
			}
			slices.Sort(ms)
			runtime.GC()
			cpu, kib, logits := loopIncremental(m, c, input)
			if kib != c.Loop.passes()*768 {
				t.Fatal(kib)
			}
			scores := int(g.forward[g.inferenceEnd-1].args[1]) + 255*c.widths[0]
			var delta float64
			for k, z := range logits {
				delta = max(delta, math.Abs(float64(z-g.mem[scores+k])))
			}
			if !(delta < .01) {
				t.Fatal("logits", plan, delta)
			}
			if runs[plan] == nil {
				runs[plan] = &result{kib: kib, arena: float64(g.size) * 4 / (1 << 20)}
			}
			rec := runs[plan]
			rec.ms = append(rec.ms, ms[1])
			rec.tokenMS = append(rec.tokenMS, cpu)
			fmt.Fprintf(&raw, "%s,%d,%.6f,%.9f,%d,%.5f,%.8f\n", plan, round, ms[1], cpu, kib, rec.arena, delta)
		}
	}
	median := func(x []float64) float64 { slices.Sort(x); return (x[3] + x[4]) / 2 }
	for _, p := range plans {
		r := runs[p]
		fmt.Fprintf(&summary, "%s,%.6f,%.9f,%d,%.5f\n", p, median(r.ms), median(r.tokenMS), r.kib, r.arena)
	}
	fmt.Print(summary.String())
	mustWiki(os.WriteFile(loopRoot+"cost-samples.csv", []byte(raw.String()), 0644))
	mustWiki(os.WriteFile(loopRoot+"cost.csv", []byte(summary.String()), 0644))
}
