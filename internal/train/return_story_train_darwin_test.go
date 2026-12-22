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

var stTrainArms = []string{"Calm", "Script", "Locate"}
var stAnswerArms = []string{"Script", "Locate", "Relay"}
var stTextArms = []string{"New", "Calm", "Script", "Locate", "Relay"}

func stLR(step int) float64 {
	if step < 1 || step > stSteps {
		panic("step")
	}
	if step <= 128 {
		return .00007 + .00018*float64(step-1)/127
	}
	return .000035 + .0001075*(1+math.Cos(math.Pi*float64(step-128)/(stSteps-128)))
}

type stRun struct {
	Arm, Name, Original, Manifest, Order, Prompts, Scenes, OriginState, Weight string
	Seed, Params                                                               int
	Blocks                                                                     []apRange
}

func (r stRun) id() [32]byte {
	return sha256.Sum256([]byte(strings.Join([]string{"story-1", r.Name, r.Original, r.Manifest, r.Order, r.Prompts, r.Scenes, r.OriginState}, "/")))
}
func (r stRun) check(t *testing.T, full bool) {
	t.Helper()
	if !slices.Contains(pgSeeds, r.Seed) || !slices.Contains(stTrainArms, r.Arm) || r.Name != pgName(r.Arm, r.Seed) || r.Params != 999492 || r.Manifest != stManifest || len(r.Original) != 64 || len(r.OriginState) != 64 || len(r.Order) != 64 || len(r.Prompts) != 64 || r.Scenes != crHash(stOrder(r.Seed)) || len(r.Blocks) > stSteps/256 || full && (len(r.Blocks) != stSteps/256 || len(r.Weight) != 64) {
		t.Fatal("story run identity", r.Name)
	}
	for i, x := range r.Blocks {
		n := x.Negative
		if x.Stop != (i+1)*256 || x.Clean.N != 256*384 || x.LR != stLR(x.Stop) || len(x.State) != 64 || x.TrainSeconds <= 0 ||
			!finite(x.Clean.Bits+x.Answer.Bits+x.Look.Loss+x.Look.Probability+x.NegativeNats+x.TrainSeconds+x.MineSeconds) ||
			n.Unique != n.Candidates[0]+n.Candidates[1] || len(n.Completions) != 64 || n.Penalties != 2*(n.Used[0]+n.Used[1]) || n.Unique > 0 && (len(n.Order) != 64 || n.Penalties != 1024) {
			t.Fatal("story step", r.Name, i)
		}
		if r.Arm == "Calm" {
			if x.Answer != (pgRate{}) || x.Look != (apHead{}) {
				t.Fatal("calm leakage")
			}
		} else if x.Answer.N != 25600 || x.Look.Count != 7168 || x.Look.Correct < 0 || x.Look.Correct > x.Look.Count || x.Look.Probability < 0 || x.Look.Probability > float64(x.Look.Count) || x.Answer.Hits < 0 || x.Answer.Hits > x.Answer.N {
			t.Fatal("story supervision", x.Stop)
		}
	}
}
func stReadRun(t *testing.T, path, arm string, seed int) stRun {
	var r stRun
	pgJSON(path+pgName(arm, seed)+"-progress.json", &r)
	r.check(t, true)
	if r.Arm != arm || r.Seed != seed {
		t.Fatal("wrong record")
	}
	return r
}

func stMatch(t *testing.T, a, b stRun) {
	if a.Original != b.Original || a.Name == b.Name || a.Seed != b.Seed || a.OriginState != b.OriginState || a.Order != b.Order || a.Prompts != b.Prompts || a.Scenes != b.Scenes {
		t.Fatal("unpaired story conditions")
	}
	for j, z := range a.Blocks {
		if z.Negative != b.Blocks[j].Negative {
			t.Fatal("negative schedule", j)
		}
	}
}
func stRestore(t *testing.T, base *model, c pixelCodec, seed int) (*optimizer, string) {
	r := mpLoadRun(t, mpRoot, pgName("New", seed))
	last := r.Checks[len(r.Checks)-1]
	file := fmt.Sprintf("%s%s-%05d.state", mpRoot, r.Name, last.Stop)
	if pgHash(t, file) != last.State {
		t.Fatal("prose checkpoint")
	}
	o := newOptimizer(pgInit(c, seed, 320))
	mustWiki(o.state(file, r.id(), true))
	if o.step != 2*pgSteps || o.m.count() != 999492 {
		t.Fatal("age or size")
	}
	for _, k := range base.names {
		if !slices.Equal(base.w[k].x, o.m.w[k].x) {
			t.Fatal("base weights", k)
		}
	}
	return o, last.State
}

type stStudy struct {
	seed           int
	g              *metalDevice
	c              pixelCodec
	start          *model
	weight         string
	normal, starts [][][]symbol
	scenes         []stScene
	fixed          [stSteps / 256]apFailure
}

func (s *stStudy) train(t *testing.T, arm string) stRun {
	o, state := stRestore(t, s.start, s.c, s.seed)
	name := pgName(arm, s.seed)
	r := stRun{Arm: arm, Name: name, Original: s.weight, OriginState: state, Manifest: stManifest, Order: pgOrderHash(s.normal), Prompts: pgOrderHash(s.starts), Scenes: crHash(s.scenes), Seed: s.seed, Params: o.m.count()}
	path := stRoot + name
	if _, e := os.Stat(path + "-progress.json"); e == nil {
		v := stReadRun(t, stRoot, arm, s.seed)
		if v.id() != r.id() || v.Weight != pgHash(t, path+".safetensors") {
			t.Fatal("story final")
		}
		fmt.Println("checked", name)
		return v
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e := os.Stat(path + "-partial.json"); e == nil {
		var v stRun
		pgJSON(path+"-partial.json", &v)
		v.check(t, false)
		if len(v.Blocks) == 0 || v.id() != r.id() {
			t.Fatal("story partial")
		}
		last := v.Blocks[len(v.Blocks)-1]
		file := fmt.Sprintf("%s-%04d.state", path, last.Stop)
		if last.State != pgHash(t, file) {
			t.Fatal("story hash")
		}
		mustWiki(o.state(file, v.id(), true))
		if o.step != pgSteps*2+last.Stop {
			t.Fatal("story age")
		}
		r = v
		fmt.Println("resumed", name, last.Stop)
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	fmt.Printf("%s start %s model=%.12s step=%d\n", time.Now().Format(time.RFC3339), name, s.weight, o.step)
	for len(r.Blocks) < stSteps/256 {
		block := len(r.Blocks)
		v := apRange{}
		v.Stop = (block + 1) * 256
		f := &s.fixed[block]
		if f.schedule == nil {
			when := time.Now()
			f.schedule, f.mine = rsMine(s.start, s.c, s.starts[block], s.seed, block)
			v.MineSeconds = time.Since(when).Seconds()
		}
		v.Negative = f.mine
		count := 0
		start := time.Now()
		for j, extra := range f.schedule {
			idx := block*256 + j
			if o.step != pgSteps*2+idx {
				t.Fatal("update count")
			}
			var clean, answer, neg metrics
			var focus apHead
			if arm == "Calm" {
				clean, neg = ulBatch(s.g, o.m, s.c, s.normal[idx], extra)
			} else {
				clean, answer, neg, focus = stBatch(s.g, o.m, s.c, s.normal[idx], s.scenes[idx], extra, arm == "Locate")
			}
			v.Clean.add(clean)
			v.Answer.add(answer)
			v.Look.add(focus)
			count += neg.n
			v.NegativeNats += neg.loss
			v.LR = stLR(idx + 1)
			mustWiki(o.update(clean.n, o.step, v.LR, true))
		}
		if count != v.Negative.Penalties || len(f.schedule) != 256 {
			t.Fatal("negative count")
		}
		v.TrainSeconds = time.Since(start).Seconds()
		file := fmt.Sprintf("%s-%04d.state", path, v.Stop)
		mustWiki(o.state(file, r.id(), false))
		v.State = pgHash(t, file)
		r.Blocks = append(r.Blocks, v)
		r.check(t, false)
		mustWiki(saveJSON(path+"-partial.json", r))
		fmt.Printf("%s %s %d bpc=%.6f story=%d/%d location=%d/%d loss=%.4f %.1fs\n", time.Now().Format(time.RFC3339), name, v.Stop, v.Clean.bpc(), v.Answer.Hits, v.Answer.N, v.Look.Correct, v.Look.Count, v.NegativeNats, v.MineSeconds+v.TrainSeconds)
	}
	qSave(t, path, o.m, s.c)
	r.Weight = pgHash(t, path+".safetensors")
	r.check(t, true)
	mustWiki(saveJSON(path+"-progress.json", r))
	fmt.Println("complete", name, r.Weight, time.Now().Format(time.RFC3339))
	return r
}

func TestReturnStoryTrain(t *testing.T) {
	key := os.Getenv("ST_TRAIN")
	if key == "" {
		t.Skip("ST_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	stInputs(t)
	g, c := apDevice(t), pgCodec(t)
	pool := mpRead(t, c, "New")
	for _, seed := range ulSeed(key) {
		m, codec, w := mpModel(t, "New", seed)
		normal, starts := stBatches(pool, seed)
		study := stStudy{seed: seed, g: g, c: codec, start: m, weight: w, normal: normal, starts: starts, scenes: stOrder(seed)}
		ctrl := study.train(t, "Calm")
		stMatch(t, ctrl, study.train(t, "Script"))
		stMatch(t, ctrl, study.train(t, "Locate"))
	}
}

func TestReturnStorySchedule(t *testing.T) {
	if math.Abs(stLR(1)-.00007) > 1e-12 || math.Abs(stLR(128)-.00025) > 1e-12 || math.Abs(stLR(stSteps)-.000035) > 1e-12 {
		t.Fatal("learning rate")
	}
	for j := 2; j <= stSteps; j++ {
		if (stLR(j) > stLR(j-1)) != (j <= 128) {
			t.Fatal("bad ramp", j)
		}
	}
}
