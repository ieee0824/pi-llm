//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const midWidth = 224
const onArchive = "experiments/2026-12-21-repetition-onset/"
const onRoot = "build/repetition-onset/"

var onArms = []string{"Small", "Medium", "Target"}

func midSeeds(t *testing.T, key string) []int {
	x := os.Getenv(key)
	if x == "" {
		t.Skip(key + "=42,77,123")
	}
	t.Chdir("../..")
	var seeds []int
	for _, s := range strings.Split(x, ",") {
		n := qInt(s)
		if !slices.Contains(pgSeeds, n) || slices.Contains(seeds, n) {
			t.Fatal("bad seed", n)
		}
		seeds = append(seeds, n)
	}
	return seeds
}

// Match the target arm's optimization from step zero. This is an extra
// experiment. It cannot enter the population for the grow-prune comparison.
func TestRepSizeTrain(t *testing.T) {
	seeds := midSeeds(t, "ONSET_TRAIN")
	c := pgCodec(t)
	rows := pgRead(t, c, "train")
	g := loopDevice(t)
	dev := pgOrder(pgRead(t, c, "dev"), 0)
	for _, seed := range seeds {
		name := pgName("Medium", seed)
		batches := pgOrder(rows, seed)
		s := pgStudy{c: c, g: g, train: batches, dev: dev, seed: seed, order: pgOrderHash(batches)}
		var o *optimizer
		var r pgLog
		for step := pgSteps; step > 0; step -= 1024 {
			if _, e := os.Stat(pgLogPath(name, step) + ".log.json"); e == nil {
				o, r = s.restore(t, name, step)
				if o.m.f != midWidth {
					t.Fatal("mid width")
				}
				break
			} else if !os.IsNotExist(e) {
				t.Fatal(e)
			}
		}
		if o == nil {
			o = newOptimizer(pgInit(c, seed, midWidth))
			r = pgLog{Name: name, Order: s.order, Seed: seed, F: midWidth}
			s.evaluate(&r, o, "initial")
		}
		fmt.Println("running", name, "from", o.step, time.Now().Format(time.RFC3339))
		for o.step < pgSteps {
			for range 4 {
				s.trainBlock(t, &r, o)
			}
			r.Step = o.step
			s.evaluate(&r, o, "trained")
			p := pgLogPath(name, o.step)
			mustWiki(o.state(p+".state", pgIdentity(name, r), false))
			mustWiki(saveJSON(p+".log.json", r))
		}
		out := c
		out.FFNWidth = midWidth
		qSave(t, pgRoot+name, o.m, out)
		r.WeightHash = pgHash(t, pgRoot+name+".safetensors")
		mustWiki(saveJSON(pgRoot+name+"-progress.json", r))
		m, _, _ := pgChecked(t, name)
		if m.count() != 861252 {
			t.Fatal("parameter count")
		}
		fmt.Println("complete", name, r.Step, m.count(), time.Now().Format(time.RFC3339))
	}
}

func TestRepSizeEval(t *testing.T) {
	seeds := midSeeds(t, "ONSET_EVAL")
	pgSamplerCheck(t)
	g := loopDevice(t)
	for _, split := range []string{"test", "reserve"} {
		rows := pgRead(t, pgCodec(t), split)
		for _, seed := range seeds {
			name := pgName("Medium", seed)
			m, c, l := pgChecked(t, name)
			if split == "reserve" {
				name += "-reserve"
			}
			path := pgRoot + name + "-final.json"
			if _, e := os.Stat(path); e == nil {
				var r pgResult
				pgJSON(path, &r)
				if r.Name != name || r.ModelSHA != l.WeightHash || r.Parity.N != 2*pgQuantity(split)*pgLength {
					t.Fatal("wrong cached evaluation", name)
				}
				pgCrossCheck(t, pgRoot, r, pgQuantity(split))
				fmt.Println("already measured", name)
				continue
			} else if !os.IsNotExist(e) {
				t.Fatal(e)
			}
			start := time.Now()
			fmt.Println("testing", name, "at", start.Format(time.RFC3339))
			r := pgResult{Name: name, ModelSHA: l.WeightHash}
			pgScore(t, g, m, c, &r, rows)
			pgFree(t, m, c, &r, rows, 128)
			pgCrossCheck(t, pgRoot, r, pgQuantity(split))
			mustWiki(saveJSON(path, r))
			fmt.Println("finished", name, time.Since(start).Round(time.Second))
		}
	}
}
