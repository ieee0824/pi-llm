//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/ieee0824/pi-llm/internal/replay"
)

func compareMetal(t *testing.T, a, b *model, ra, rb metrics) (float64, float64, float64) {
	t.Helper()
	if ra.n != rb.n || ra.n == 0 {
		t.Fatalf("target count %d vs %d", ra.n, rb.n)
	}
	loss := math.Abs(ra.loss-rb.loss) / float64(ra.n)
	var ss, diff, weight float64
	for _, k := range a.names {
		x, y := a.w[k], b.w[k]
		for j, g := range x.g {
			ss += float64(g) * float64(g)
			delta := float64(g - y.g[j])
			diff += delta * delta
			weight = max(weight, math.Abs(float64(x.x[j]-y.x[j])))
		}
	}
	grad := math.Sqrt(diff / ss)
	if !(loss <= 1e-4 && grad <= 1e-3 && weight <= 1e-4) {
		t.Fatalf("loss diff %g relative gradient %g weight diff %g", loss, grad, weight)
	}
	return loss, grad, weight
}

func TestMetalParity(t *testing.T) {
	for _, arch := range []string{"tf", "wm"} {
		c := config{Task: "trace", Arch: arch, Width: 8, Seed: 42, Batch: 2}
		s, _, _ := c.spec()
		gpu, err := newMetal(c, s)
		if err != nil {
			t.Fatal(err)
		}
		defer gpu.close()
		for _, batch := range [][]example{
			{{[]int{1, 4, 3, 4, 2, 1}, []int{1, 3, 5}}, {[]int{5, 2, 2, 1}, []int{3}}},
			{{[]int{3, 3, 1, 5, 2, 3, 4}, []int{1, 2, 5, 6}}, {[]int{3, 4, 5, 4, 1, 3, 1}, []int{3, 6}}},
			{{[]int{1, 2}, []int{1}}, {[]int{3, 1}, []int{1}}},
			{{[]int{1, 2, 3}, []int{1, 2}}, {[]int{3, 1}, []int{1}}},
		} {
			for _, warm := range []int{0, 1, 5} {
				a, b := newModel(s, 42), newModel(s, 42)
				var ra, rb metrics
				for _, x := range batch {
					a.sample(x, warm, true, &ra)
				}
				if err := gpu.batch(b, batch, warm, &rb); err != nil {
					t.Fatal(err)
				}
				for _, m := range []*model{a, b} {
					if err := newOptimizer(m).update(ra.n, 0, .0001, true); err != nil {
						t.Fatal(err)
					}
				}
				compareMetal(t, a, b, ra, rb)
			}
		}
	}
}

// Opt in because this test requires prepared corpora and writes a timing log.
func TestMetalTiming(t *testing.T) {
	path := os.Getenv("PILLM_TIMING")
	if path == "" {
		t.Skip("set PILLM_TIMING to a CSV path")
	}
	t.Chdir("../..")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintln(f, "task,arch,parameters,batch,max_tokens,trial,first,cpu_ms,metal_ms,speedup,targets_5_steps,loss_diff,grad_relative,weight_max,cpu_last_loss,metal_last_loss")
	for _, c := range []config{
		{Task: "kin", Arch: "wm", Width: 8, Batch: 64, Seed: 42},
		{Task: "ja", Arch: "tf", Width: 8, Batch: 4, Tokens: 32, Seed: 42},
		{Task: "wm", Arch: "wm", Width: 8, Batch: 4, Tokens: 32, Seed: 42},
	} {
		s, file, err := c.spec()
		if err != nil {
			t.Fatal(err)
		}
		d, err := c.dataset(s, file)
		if err != nil {
			t.Fatal(err)
		}
		gpu, err := newMetal(c, s)
		if err != nil {
			t.Fatal(err)
		}
		for trial := range 3 {
			var models [2]*model
			var first [2]metrics
			var ms, last [2]float64
			var counts [2]int
			var loss, grad, weight float64
			for j := range 2 {
				id := (j + trial) % 2
				dev := []accelerator{nil, gpu}[id]
				m := newModel(s, c.Seed)
				o := newOptimizer(m)
				fixed := codes(c.Seed)
				rot := replay.NewRandom(c.Seed + 44000)
				next := c.stream(d, s)
				step := func() metrics {
					lr, age, warm := c.schedule(o.step)
					m.clear()
					if c.fixedKin() {
						rotateCodes(m.emb.x, fixed, rot)
					}
					r, e := trainBatch(m, c, next, warm, o.step, dev)
					if e != nil || !finite(r.loss) {
						t.Fatalf("%v loss %g", e, r.loss)
					}
					if err := o.update(r.n, age, lr, c.Task != "ja" && c.Task != "wm"); err != nil {
						t.Fatal(err)
					}
					if c.fixed() {
						copy(m.emb.x, fixed)
					}
					return r
				}
				first[id] = step()
				// Capture the first update before this model advances.
				snapshot := newModel(s, c.Seed)
				for k, v := range m.w {
					copy(snapshot.w[k].x, v.x)
					copy(snapshot.w[k].g, v.g)
				}
				models[id] = snapshot
				if j == 1 {
					loss, grad, weight = compareMetal(t, models[0], models[1], first[0], first[1])
				}
				step()
				start := time.Now()
				for range 5 {
					r := step()
					counts[id] += r.n
					last[id] = r.loss / float64(r.n)
				}
				ms[id] = float64(time.Since(start)) / 5e6
			}
			if counts[0] != counts[1] {
				t.Fatal("target count diverged")
			}
			line := fmt.Sprintf("%s,%s,%d,%d,%d,%d,%s,%.6f,%.6f,%.4f,%d,%.8g,%.8g,%.8g,%.8f,%.8f", c.Task, c.Arch, models[0].count(), c.Batch, c.Tokens, trial+1, []string{"cpu", "metal"}[trial%2], ms[0], ms[1], ms[0]/ms[1], counts[0], loss, grad, weight, last[0], last[1])
			t.Log(line)
			if _, err := fmt.Fprintln(f, line); err != nil {
				t.Fatal(err)
			}
		}
		gpu.close()
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
}

// TestSweepTiming compares the same optimizer and data stream in all six
// orders. Keep each graph resident to avoid measuring device setup.
func TestSweepTiming(t *testing.T) {
	path := os.Getenv("PILLM_SWEEP_TIMING")
	if path == "" {
		t.Skip("set PILLM_SWEEP_TIMING to a CSV path")
	}
	t.Chdir("../..")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintln(f, "task,batch,max_tokens,order,mode,ms_per_step,targets_5_steps,arena_bytes,loss_diff,grad_relative,weight_max,last_loss")
	for _, c := range []config{
		{Task: "wm", Arch: "wm", Width: 8, Batch: 4, Tokens: 32, Seed: 42},
		{Task: "wm", Arch: "wm", Width: 8, Batch: 8, Tokens: 64, Seed: 42},
		{Task: "kin", Arch: "wm", Width: 8, Batch: 64, Seed: 42},
	} {
		t.Run(fmt.Sprintf("%s-%d", c.Task, c.Batch), func(t *testing.T) {
			s, file, err := c.spec()
			if err != nil {
				t.Fatal(err)
			}
			d, err := c.dataset(s, file)
			if err != nil {
				t.Fatal(err)
			}
			var devices [3]*metalDevice
			for id := range devices {
				dev, err := newMetal(c, s)
				if err != nil {
					t.Fatal(err)
				}
				defer dev.close()
				devices[id] = dev.(*metalDevice)
				devices[id].mode = sweepMode(id)
			}
			for _, order := range []string{"ABC", "CBA", "BCA", "ACB", "CAB", "BAC"} {
				var models [3]*model
				var steps [3]func() metrics
				var first [3]metrics
				var diffs [3][3]float64
				for id, gpu := range devices {
					m := newModel(s, c.Seed)
					models[id] = m
					o := newOptimizer(m)
					fixed := codes(c.Seed)
					rot := replay.NewRandom(c.Seed + 44000)
					next := c.stream(d, s)
					steps[id] = func() metrics {
						lr, age, warm := c.schedule(o.step)
						m.clear()
						if c.fixedKin() {
							rotateCodes(m.emb.x, fixed, rot)
						}
						r, e := trainBatch(m, c, next, warm, o.step, gpu)
						if e != nil || !finite(r.loss) {
							t.Fatalf("%v loss %g", e, r.loss)
						}
						if err := o.update(r.n, age, lr, c.fixedKin()); err != nil {
							t.Fatal(err)
						}
						if c.fixed() {
							copy(m.emb.x, fixed)
						}
						return r
					}
					first[id] = steps[id]()
					if id != 0 {
						diff := &diffs[id]
						diff[0], diff[1], diff[2] = compareMetal(t, models[0], m, first[0], first[id])
					}
				}
				var count int
				for _, mode := range order {
					id := mode - 'A'
					step := steps[id]
					step()
					start := time.Now()
					var last metrics
					n := 0
					for range 5 {
						last = step()
						n += last.n
					}
					ms := float64(time.Since(start)) / 5e6
					if count != 0 && count != n {
						t.Fatal("target counts differ")
					}
					count = n
					delta := diffs[id]
					if _, err := fmt.Fprintf(f, "%s,%d,%d,%s,%c,%.6f,%d,%d,%.8g,%.8g,%.8g,%.9f\n", c.Task, c.Batch, c.Tokens, order, mode, ms, n, devices[id].size*4, delta[0], delta[1], delta[2], last.loss/float64(last.n)); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
}
