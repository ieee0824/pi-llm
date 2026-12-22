//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

// No new loss or optimizer. Reuse both the role experiment's labels and
// the exact negative-example schedule of Cross. A progress file from
// either of the other arms must never be accepted as a resume point.
func gdCheckRun(t *testing.T, arm string, r, ref apProgress, finish bool) {
	t.Helper()
	if arm != "Narrow" && arm != "Wide" || r.Name != pgName(arm, ref.Seed) || r.Seed != ref.Seed || r.Scenes != crHash(gdOrder(r.Seed, arm)) || r.Manifest != gdManifest || ref.Name != pgName("Cross", r.Seed) || len(ref.Blocks) != 16 {
		t.Fatal("arm", r.Name)
	}
	if ref.Order != r.Order || ref.Prompts != r.Prompts || ref.Original != r.Original {
		t.Fatal("starting point")
	}
	r.Name, r.Manifest = pgName("Point", r.Seed), apManifest
	r.validate(t, finish)
	for i, b := range r.Blocks {
		v := ref.Blocks[i]
		if b.Negative != v.Negative || b.Clean.N != v.Clean.N || b.Answer.N != v.Answer.N || b.Look.Count != v.Look.Count || b.LR != v.LR {
			t.Fatal("unpaired block", i)
		}
	}
}
func gdLoadRun(t *testing.T, path, arm string, ref apProgress) apProgress {
	var r apProgress
	pgJSON(path+pgName(arm, ref.Seed)+"-progress.json", &r)
	gdCheckRun(t, arm, r, ref, true)
	return r
}
func gdTrain(t *testing.T, s *apStudy, arm string, ref apProgress) {
	seed := s.seed
	prefix := gdRoot + pgName(arm, seed)
	if _, e := os.Stat(prefix + "-progress.json"); e == nil {
		r := gdLoadRun(t, gdRoot, arm, ref)
		if r.Weight != pgHash(t, prefix+".safetensors") {
			t.Fatal("weight mismatch")
		}
		fmt.Println("checked", r.Name)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	o, base := s.restore(t, pgName("Target", seed), pgSteps)
	if o.step != pgSteps || base.F != 320 || o.m.count() != 999492 || s.original != ref.Original {
		t.Fatal("restored base")
	}
	for _, k := range s.source.names {
		if !slices.Equal(o.m.w[k].x, s.source.w[k].x) {
			t.Fatal("state", k)
		}
	}
	rows := gdOrder(seed, arm)
	r := apProgress{Name: pgName(arm, seed), Seed: seed, Params: o.m.count(), Original: s.original, Order: pgOrderHash(s.train), Prompts: pgOrderHash(s.prompts), Scenes: crHash(rows), Manifest: gdManifest}
	gdCheckRun(t, arm, r, ref, false)
	file := func(n int) string { return fmt.Sprintf("%s-%04d.state", prefix, n) }
	if _, e := os.Stat(prefix + "-partial.json"); e == nil {
		id := r.id()
		pgJSON(prefix+"-partial.json", &r)
		gdCheckRun(t, arm, r, ref, false)
		if len(r.Blocks) == 0 || r.id() != id {
			t.Fatal("identity")
		}
		last := r.Blocks[len(r.Blocks)-1]
		if last.State != pgHash(t, file(last.Stop)) {
			t.Fatal("resume")
		}
		mustWiki(o.state(file(last.Stop), id, true))
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	fmt.Println(time.Now().Format(time.RFC3339), "training", r.Name, "from block", len(r.Blocks))
	for j := len(r.Blocks); j < 16; j++ {
		block := apRange{}
		block.Stop = 256 * (j + 1)
		f := &s.failures[j]
		if f.schedule == nil {
			started := time.Now()
			f.schedule, f.mine = ulMine(s.source, s.c, s.prompts[j], seed, j)
			block.MineSeconds = time.Since(started).Seconds()
		}
		if f.mine != ref.Blocks[j].Negative || len(f.schedule) != 256 {
			t.Fatal("negative schedule", j)
		}
		block.Negative = f.mine
		penalties := 0
		start := time.Now()
		for k, v := range f.schedule {
			i := j*256 + k
			if o.step != pgSteps+i {
				t.Fatal("optimizer position")
			}
			normal, answer, neg, look := apBatch(s.g, o.m, s.c, s.train[i], rows[i], v, true)
			penalties += neg.n
			block.Clean.add(normal)
			block.Answer.add(answer)
			block.Look.add(look)
			block.NegativeNats += neg.loss
			block.LR = apLR(i + 1)
			mustWiki(o.update(normal.n, o.step, block.LR, true))
		}
		if penalties != block.Negative.Penalties {
			t.Fatal("penalty count")
		}
		block.TrainSeconds = time.Since(start).Seconds()
		mustWiki(o.state(file(block.Stop), r.id(), false))
		block.State = pgHash(t, file(block.Stop))
		r.Blocks = append(r.Blocks, block)
		gdCheckRun(t, arm, r, ref, false)
		mustWiki(saveJSON(prefix+"-partial.json", r))
		fmt.Printf("%s %s %d text=%.6f answer=%.6f focus=%d/%d %.1fs\n", time.Now().Format(time.RFC3339), r.Name, block.Stop, block.Clean.bpc(), block.Answer.bpc(), block.Look.Correct, block.Look.Count, block.TrainSeconds+block.MineSeconds)
	}
	qSave(t, prefix, o.m, s.c)
	r.Weight = pgHash(t, prefix+".safetensors")
	gdCheckRun(t, arm, r, ref, true)
	mustWiki(saveJSON(prefix+"-progress.json", r))
	fmt.Println(time.Now().Format(time.RFC3339), "complete", r.Name, r.Weight)
}
func TestGapLengthTrain(t *testing.T) {
	k := os.Getenv("GD_TRAIN")
	if k == "" {
		t.Skip("GD_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	gdInputs(t)
	g, c := apDevice(t), pgCodec(t)
	pool := pgRead(t, c, "train")
	for _, seed := range ulSeed(k) {
		ref := cxLoadRun(t, cxRoot, pgName("Cross", seed))
		cxPairRuns(t, apLoadRun(t, apRoot, pgName("Point", seed)), ref)
		m, codec, start := pgChecked(t, pgName("Target", seed))
		normal, prompts := apBatches(pool, seed)
		study := apStudy{pgStudy: pgStudy{c: codec, g: g, train: normal, seed: seed, order: pgOrderHash(pgOrder(pool, seed))}, source: m, original: start.WeightHash, prompts: prompts}
		for _, arm := range gdArms[1:] {
			gdTrain(t, &study, arm, ref)
		}
	}
}
