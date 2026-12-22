//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const apManifest = "0cf683eff375812b47683c864a1a2ecb6ea50f2cb1c9cde6c496a3bea3321b98"

var apArms = []string{"Fixed", "Joint", "Write", "Point"}

type apRange struct {
	ulInterval
	Answer pgRate
	Look   apHead
}
type apProgress struct {
	Name, Original, Order, Prompts, Scenes, Manifest, Weight string
	Seed, Params                                             int
	Blocks                                                   []apRange
}

func (r apProgress) id() [32]byte {
	return sha256.Sum256([]byte(strings.Join([]string{"ap-1", r.Name, r.Original, r.Order, r.Prompts, r.Scenes, r.Manifest}, "/")))
}

func apLR(step int) float64 {
	if step < 1 || step > apSteps {
		panic("step")
	}
	if step <= 256 {
		return .00007 + .00018*float64(step-1)/255
	}
	return .000035 + .0001075*(1+math.Cos(math.Pi*float64(step-256)/(apSteps-256)))
}
func apInputs(t *testing.T) {
	if pgHash(t, apRoot+"data.sha256") != apManifest {
		t.Fatal("new manifest")
	}
	b, e := os.ReadFile(apRoot + "data.sha256")
	mustWiki(e)
	for _, p := range []string{"natural.jsonl", "orders.csv", "sources.csv"} {
		path := apRoot + p
		if !strings.Contains(string(b), pgHash(t, path)+"  "+path+"\n") {
			t.Fatal("changed input", p)
		}
	}
}

func (r apProgress) validate(t *testing.T, finish bool) {
	if !slices.Contains(pgSeeds, r.Seed) || (r.Name != pgName("Write", r.Seed) && r.Name != pgName("Point", r.Seed)) || r.Params != 999492 || r.Manifest != apManifest || len(r.Order) != 64 || len(r.Prompts) != 64 || len(r.Scenes) != 64 || len(r.Original) != 64 || len(r.Blocks) > 16 || finish && (len(r.Blocks) != 16 || len(r.Weight) != 64) {
		t.Fatal("progress", r.Name)
	}
	for j, b := range r.Blocks {
		if b.Stop != 256*(j+1) || b.LR != apLR(b.Stop) || b.Clean.N != 98304 || b.Answer.N != 2816 || b.Look.Count != 1792 || b.Look.Correct < 0 || b.Look.Correct > b.Look.Count || b.Look.Probability < 0 || b.Look.Probability > float64(b.Look.Count) || b.Look.Loss < 0 || !finite(b.Clean.Bits+b.Answer.Bits+b.Look.Probability+b.Look.Loss+b.NegativeNats+b.TrainSeconds) || b.TrainSeconds <= 0 || len(b.State) != 64 {
			t.Fatal("block totals", r.Name, j)
		}
		x := b.Negative
		if x.Unique != x.Candidates[0]+x.Candidates[1] || len(x.Completions) != 64 || x.Penalties != 2*(x.Used[0]+x.Used[1]) || x.Unique > 0 && (x.Penalties != 1024 || len(x.Order) != 64) {
			t.Fatal("negatives", r.Name, j)
		}
	}
}
func apLoadRun(t *testing.T, path, name string) apProgress {
	var p apProgress
	pgJSON(path+name+"-progress.json", &p)
	p.validate(t, true)
	if name != p.Name {
		t.Fatal(name)
	}
	return p
}
func apPaired(t *testing.T, a, b apProgress) {
	if a.Seed != b.Seed || a.Original != b.Original || a.Order != b.Order || a.Prompts != b.Prompts || a.Scenes != b.Scenes || a.Name == b.Name {
		t.Fatal("origins")
	}
	for j := range a.Blocks {
		if a.Blocks[j].Negative != b.Blocks[j].Negative {
			t.Fatal("negative schedule", j)
		}
	}
}

type apFailure struct {
	schedule [][]ulNegative
	mine     ulMined
}
type apStudy struct {
	pgStudy
	source    *model
	original  string
	prompts   [][][]symbol
	questions []crGroup
	failures  [16]apFailure
}

func (s *apStudy) run(t *testing.T, arm string) apProgress {
	o, base := s.restore(t, pgName("Target", s.seed), pgSteps)
	if base.F != 320 || o.m.count() != 999492 {
		t.Fatal("target")
	}
	for _, k := range s.source.names {
		if !slices.Equal(o.m.w[k].x, s.source.w[k].x) {
			t.Fatal("weights", k)
		}
	}
	name := pgName(arm, s.seed)
	r := apProgress{Name: name, Seed: s.seed, Params: o.m.count(), Original: s.original, Order: pgOrderHash(s.train), Prompts: pgOrderHash(s.prompts), Scenes: crHash(s.questions), Manifest: apManifest}
	orders, e := os.ReadFile(apRoot + "orders.csv")
	mustWiki(e)
	if !strings.Contains(string(orders), fmt.Sprintf("\n%d,4096,28672,%s,%s,%s\n", s.seed, r.Order, r.Prompts, r.Scenes)) {
		t.Fatal("order changed")
	}
	prefix := apRoot + name
	if _, e := os.Stat(prefix + "-progress.json"); e == nil {
		p := apLoadRun(t, apRoot, name)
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
		p.validate(t, false)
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
		count := 0
		start := time.Now()
		for k, n := range f.schedule {
			i := j*256 + k
			if o.step != pgSteps+i {
				t.Fatal("step")
			}
			score, ans, neg, look := apBatch(s.g, o.m, s.c, s.train[i], s.questions[i], n, arm == "Point")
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
		r.validate(t, false)
		mustWiki(saveJSON(prefix+"-partial.json", r))
		fmt.Printf("%s %s %d text=%.6f answer=%.6f focus=%d/%d penalties=%d %.1fs\n", time.Now().Format(time.RFC3339), name, z.Stop, z.Clean.bpc(), z.Answer.bpc(), z.Look.Correct, z.Look.Count, count, z.TrainSeconds+z.MineSeconds)
	}
	qSave(t, prefix, o.m, s.c)
	r.Weight = pgHash(t, prefix+".safetensors")
	r.validate(t, true)
	mustWiki(saveJSON(prefix+"-progress.json", r))
	fmt.Println("complete", r.Name, r.Weight, time.Now().Format(time.RFC3339))
	return r
}

func TestAnswerPositionTrain(t *testing.T) {
	k := os.Getenv("POINT_TRAIN")
	if k == "" {
		t.Skip("POINT_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	apInputs(t)
	g, c := apDevice(t), pgCodec(t)
	pool := pgRead(t, c, "train")
	for _, seed := range ulSeed(k) {
		m, codec, r := pgChecked(t, pgName("Target", seed))
		normal, starts := apBatches(pool, seed)
		study := apStudy{pgStudy: pgStudy{c: codec, g: g, train: normal, seed: seed, order: pgOrderHash(pgOrder(pool, seed))}, source: m, original: r.WeightHash, prompts: starts, questions: apOrder(seed)}
		plain := study.run(t, "Write")
		point := study.run(t, "Point")
		apPaired(t, plain, point)
	}
}

func TestAnswerPositionPlan(t *testing.T) {
	for _, seed := range pgSeeds {
		rows := apOrder(seed)
		for i := range 16 {
			n := 0
			for _, h := range rows[i*256 : (i+1)*256] {
				n += len([]rune(h.Names[0])) * 4
			}
			if n != 1792 {
				t.Fatal("answer count")
			}
		}
	}
	if math.Abs(apLR(1)-.00007) > 1e-15 || math.Abs(apLR(256)-.00025) > 1e-15 || math.Abs(apLR(apSteps)-.000035) > 1e-15 {
		t.Fatal("learning rate")
	}
	for i := 2; i <= apSteps; i++ {
		if (i <= 256) != (apLR(i) > apLR(i-1)) {
			t.Fatal("lr", i)
		}
	}
}
