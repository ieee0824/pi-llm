//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

// A throughput and graph re-allocation check using no corpus or trained weights.
func TestPruneGrowPilot(t *testing.T) {
	if os.Getenv("PG_PILOT") != "1" {
		t.Skip("PG_PILOT=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	g := loopDevice(t)
	rng := rand.New(rand.NewPCG(80, 3))
	batch := make([][]symbol, 8)
	for k := range batch {
		batch[k] = make([]symbol, 65)
		for i := range batch[k] {
			batch[k][i] = absent
			batch[k][i][0] = rng.IntN(4096) + 256
		}
	}
	for _, f := range []int{128, 112, 192, 168, 256, 224, 320} {
		a := pgInit(c, 19, f)
		b := pgInit(c, 19, f)
		col := batch[0][:9]
		cpu := c.reference(a, col)
		gpu, e := g.pixelBatch(b, c, [][]symbol{col}, true)
		mustWiki(e)
		d, grad, _ := compareMetal(t, a, b, cpu, gpu)
		fmt.Printf("parity f=%d params=%d loss=%g grad=%g\n", f, b.count(), d, grad)
		if f != 128 && f != 320 {
			continue
		}
		o := newOptimizer(b)
		for _, n := range []int{4, 8} {
			var tick time.Time
			for i := range 21 {
				if i == 1 {
					tick = time.Now()
				}
				met, e := g.pixelBatch(b, c, batch[:n], true)
				mustWiki(e)
				mustWiki(o.update(met.n, o.step, .0002, true))
			}
			s := time.Since(tick).Seconds() / 20
			fmt.Printf("timing f=%d %dx64 arena=%dMiB %.5fs/step %.2f chars/s\n", f, n, 4*g.size/(1<<20), s, float64(n*64)/s)
		}
	}
}

// Run a miniature full cycle on synthetic symbols. This also checks that
// feeding calibration batches does not mutate the optimizer or parameters.
func TestPruneGrowFlow(t *testing.T) {
	if os.Getenv("PG_FLOW") != "1" {
		t.Skip("PG_FLOW=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	s := pgStudy{c: c, g: loopDevice(t), seed: 65}
	rng := rand.New(rand.NewPCG(93, 65))
	for range 6 * pgBatches {
		batch := make([][]symbol, 2*pgHalf)
		for i := range batch {
			batch[i] = make([]symbol, pgLength+1)
			for j := range batch[i] {
				batch[i][j] = absent
				batch[i][j][0] = 256 + rng.IntN(4096)
			}
		}
		s.cal = append(s.cal, batch)
	}
	dir := t.TempDir() + "/check"
	o := newOptimizer(pgInit(c, 65, 128))
	var id [32]byte
	train := func() {
		y, e := s.g.pixelBatch(o.m, c, s.cal[0], true)
		mustWiki(e)
		mustWiki(o.update(y.n, o.step, .0002, true))
	}
	check := func() {
		c.FFNWidth = o.m.f
		qSave(t, dir, o.m, c)
	}
	for i := range 3 {
		train()
		check()
		mustWiki(o.state(dir+".state", id, false))
		slim, pr := s.prune(o, i, -1)
		mustWiki(o.state(dir+".after", id, false))
		if pgHash(t, dir+".state") != pgHash(t, dir+".after") {
			t.Fatal("mutated while scoring")
		}
		other := newOptimizer(pgInit(c, 13, o.m.f))
		mustWiki(other.state(dir+".state", id, true))
		control, rr := s.prune(other, i, pr.Before-pr.After)
		if control.m.f != slim.m.f || rr.Before != pr.Before || rr.Guard != pr.Guard {
			t.Fatal("unmatched control")
		}
		o = slim
		train()
		check()
		before := pgMeasure(s.g, o.m, c, s.cal[:1])
		var ev pgChange
		o, ev = s.grow(t, o, i)
		after := pgMeasure(s.g, o.m, c, s.cal[:1])
		if d := after.bpc() - before.bpc(); d < -1e-5 || d > 1e-5 {
			t.Fatal("grew", d)
		}
		train()
		train()
		check()
		fmt.Printf("round %d f=%d -> %d -> %d CPU max |delta| %g Metal delta %.9g\n", i+1, pr.Before, pr.After, ev.After, ev.IdentityMax, after.bpc()-before.bpc())
	}
}
