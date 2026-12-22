//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

func cxValidate(t *testing.T, r apProgress, finish bool) {
	if r.Manifest != cxManifest || r.Name != pgName("Cross", r.Seed) || r.Scenes != crHash(cxOrder(r.Seed)) {
		t.Fatal("cross identity", r.Name)
	}
	// Apply exactly the reference arm's count and rate checks on a copy.
	r.Name, r.Manifest = pgName("Point", r.Seed), apManifest
	r.validate(t, finish)
}
func cxLoadRun(t *testing.T, path, name string) apProgress {
	var r apProgress
	pgJSON(path+name+"-progress.json", &r)
	cxValidate(t, r, true)
	if r.Name != name {
		t.Fatal("cross identity", name)
	}
	return r
}
func cxPairRuns(t *testing.T, point, cross apProgress) {
	if point.Scenes != crHash(apOrder(point.Seed)) || cross.Scenes != crHash(cxOrder(point.Seed)) || point.Scenes == cross.Scenes {
		t.Fatal("expected matched transformation")
	}
	cross.Scenes = point.Scenes
	apPaired(t, point, cross)
}
func cxRun(t *testing.T, s *apStudy, ref apProgress) apProgress {
	o, base := s.restore(t, pgName("Target", s.seed), pgSteps)
	if base.F != 320 || o.m.count() != 999492 {
		t.Fatal("target")
	}
	for _, k := range s.source.names {
		if !slices.Equal(o.m.w[k].x, s.source.w[k].x) {
			t.Fatal("weights", k)
		}
	}
	name := pgName("Cross", s.seed)
	r := apProgress{Name: name, Seed: s.seed, Params: o.m.count(), Original: s.original, Order: pgOrderHash(s.train), Prompts: pgOrderHash(s.prompts), Scenes: crHash(s.questions), Manifest: cxManifest}
	if ref.Name != pgName("Point", s.seed) || len(ref.Blocks) != 16 {
		t.Fatal("paired control")
	}
	if ref.Original != r.Original || ref.Order != r.Order || ref.Prompts != r.Prompts || ref.Scenes != crHash(apOrder(s.seed)) {
		t.Fatal("mismatched source")
	}
	prefix := cxRoot + name
	if _, e := os.Stat(prefix + "-progress.json"); e == nil {
		p := cxLoadRun(t, cxRoot, name)
		if p.id() != r.id() || p.Weight != pgHash(t, prefix+".safetensors") {
			t.Fatal("wrong run")
		}
		fmt.Println("checked", name)
		return p
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e := os.Stat(prefix + "-partial.json"); e == nil {
		var p apProgress
		pgJSON(prefix+"-partial.json", &p)
		cxValidate(t, p, false)
		if p.id() != r.id() || len(p.Blocks) == 0 {
			t.Fatal("partial")
		}
		last := p.Blocks[len(p.Blocks)-1]
		file := fmt.Sprintf("%s-%04d.state", prefix, last.Stop)
		if last.State != pgHash(t, file) {
			t.Fatal("state")
		}
		mustWiki(o.state(file, p.id(), true))
		if o.step != pgSteps+last.Stop {
			t.Fatal("age")
		}
		r = p
		fmt.Println("resumed", name, last.Stop)
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	fmt.Println(time.Now().Format(time.RFC3339), "training", name)
	for len(r.Blocks) < 16 {
		j := len(r.Blocks)
		z := apRange{}
		z.Stop = (j + 1) * 256
		f := &s.failures[j]
		if f.schedule == nil {
			start := time.Now()
			f.schedule, f.mine = ulMine(s.source, s.c, s.prompts[j], s.seed, j)
			z.MineSeconds = time.Since(start).Seconds()
		}
		z.Negative = f.mine
		if z.Negative != ref.Blocks[j].Negative {
			t.Fatal("negative schedule", j)
		}
		count := 0
		start := time.Now()
		for k, n := range f.schedule {
			i := j*256 + k
			if o.step != pgSteps+i {
				t.Fatal("step")
			}
			score, ans, neg, look := apBatch(s.g, o.m, s.c, s.train[i], s.questions[i], n, true)
			count += neg.n
			z.NegativeNats += neg.loss
			z.Clean.add(score)
			z.Answer.add(ans)
			z.Look.add(look)
			z.LR = apLR(i + 1)
			mustWiki(o.update(score.n, o.step, z.LR, true))
		}
		z.TrainSeconds = time.Since(start).Seconds()
		if count != z.Negative.Penalties || len(f.schedule) != 256 {
			t.Fatal("penalties")
		}
		file := fmt.Sprintf("%s-%04d.state", prefix, z.Stop)
		mustWiki(o.state(file, r.id(), false))
		z.State = pgHash(t, file)
		r.Blocks = append(r.Blocks, z)
		cxValidate(t, r, false)
		mustWiki(saveJSON(prefix+"-partial.json", r))
		fmt.Printf("%s %s %d text=%.6f answer=%.6f focus=%d/%d penalties=%d %.1fs\n", time.Now().Format(time.RFC3339), name, z.Stop, z.Clean.bpc(), z.Answer.bpc(), z.Look.Correct, z.Look.Count, count, z.TrainSeconds+z.MineSeconds)
	}
	qSave(t, prefix, o.m, s.c)
	r.Weight = pgHash(t, prefix+".safetensors")
	cxValidate(t, r, true)
	mustWiki(saveJSON(prefix+"-progress.json", r))
	fmt.Println("complete", r.Name, r.Weight, time.Now().Format(time.RFC3339))
	return r
}

func TestRecombinationTrain(t *testing.T) {
	k := os.Getenv("CX_TRAIN")
	if k == "" {
		t.Skip("CX_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	apInputs(t)
	cxInputs(t)
	g, c := apDevice(t), pgCodec(t)
	pool := pgRead(t, c, "train")
	for _, seed := range ulSeed(k) {
		m, codec, r := pgChecked(t, pgName("Target", seed))
		normal, starts := apBatches(pool, seed)
		study := apStudy{pgStudy: pgStudy{c: codec, g: g, train: normal, seed: seed, order: pgOrderHash(pgOrder(pool, seed))}, source: m, original: r.WeightHash, prompts: starts, questions: cxOrder(seed)}
		point := apLoadRun(t, apRoot, pgName("Point", seed))
		cross := cxRun(t, &study, point)
		cxPairRuns(t, point, cross)
	}
}
