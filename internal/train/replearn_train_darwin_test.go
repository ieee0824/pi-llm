//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const ulSteps = 1024
const ulDataHash = "e33bbe50c21d8ba636b8c67c43141856e6720d53a57e4619713b5c1a8f5eec03"

var ulArms = []string{"Base", "Plain", "Fixed", "Refresh"}

type ulInterval struct {
	Stop                                    int
	LR                                      float64
	State                                   string
	Clean                                   pgRate
	Negative                                ulMined
	NegativeNats, MineSeconds, TrainSeconds float64
}
type ulRun struct {
	Name, Original, Weight, Order, Prompts string
	Seed, Params                           int
	Blocks                                 []ulInterval
}

func ulBatches(rows [2][][]symbol, seed int) ([][][]symbol, [][][]symbol) {
	r := rand.New(rand.NewPCG(20261222, uint64(seed)))
	clean := make([][][]symbol, ulSteps)
	mine := make([][][]symbol, 4)
	for _, split := range rows {
		ids := r.Perm(len(split))
		for i, k := range ids[:3072] {
			clean[i/3] = append(clean[i/3], split[k])
		}
		for i, k := range ids[3072 : 3072+512] {
			mine[i/128] = append(mine[i/128], split[k][:ulPrefix:ulPrefix])
		}
	}
	return clean, mine
}

func ulSeed(key string) []int {
	var seeds []int
	for _, k := range strings.Split(key, ",") {
		v := qInt(k)
		if !slices.Contains(pgSeeds, v) || slices.Contains(seeds, v) {
			panic("seed")
		}
		seeds = append(seeds, v)
	}
	return seeds
}

func ulLoadRun(t *testing.T, root, name string) ulRun {
	b, e := os.ReadFile(root + name + "-progress.json")
	mustWiki(e)
	var r ulRun
	mustWiki(json.Unmarshal(b, &r))
	if r.Name != name || r.Params != 999492 || len(r.Blocks) != 4 || len(r.Weight) != 64 || len(r.Original) != 64 {
		t.Fatal("inconsistent progress", name)
	}
	return r
}

func ulLR(i int) float64 {
	return .000035 + .0000175*(1+math.Cos(math.Pi*float64(i)/(ulSteps-1)))
}

func ulTrainArm(t *testing.T, g *metalDevice, base *model, s *pgStudy, clean, prompts [][][]symbol, arm string) ulRun {
	t.Helper()
	name := pgName(arm, s.seed)
	startName := pgName("Target", s.seed)
	o, pg := s.restore(t, startName, pgSteps)
	for _, k := range base.names {
		if !slices.Equal(base.w[k].x, o.m.w[k].x) {
			t.Fatal("origin", name, k)
		}
	}
	run := ulRun{Name: name, Original: pgHash(t, pgRoot+startName+".safetensors"), Order: pgOrderHash(clean), Prompts: pgOrderHash(prompts), Params: o.m.count(), Seed: s.seed}
	if pg.Order != s.order || pg.F != 320 || o.step != pgSteps || o.m.count() != 999492 {
		t.Fatal("wrong checkpoint")
	}
	if _, e := os.Stat(ulRoot + name + "-progress.json"); e == nil {
		done := ulLoadRun(t, ulRoot, name)
		if done.Original != run.Original || done.Order != run.Order || done.Prompts != run.Prompts || done.Weight != pgHash(t, ulRoot+name+".safetensors") {
			t.Fatal("changed files", name)
		}
		fmt.Println("checked", name)
		return done
	}
	for block := range 4 {
		stage := ulInterval{Stop: (block + 1) * 256}
		schedule := make([][]ulNegative, 256)
		if arm != "Plain" {
			src := base
			if arm == "Refresh" {
				src = o.m
			}
			start := time.Now()
			schedule, stage.Negative = ulMine(src, s.c, prompts[block], s.seed, block)
			stage.MineSeconds = time.Since(start).Seconds()
			fmt.Printf("%s %s mine block=%d candidates=%v unique=%d %.1fs\n", time.Now().Format(time.RFC3339), name, block, stage.Negative.Candidates, stage.Negative.Unique, stage.MineSeconds)
		}
		start := time.Now()
		var sampled int
		for i, extra := range schedule {
			step := block*256 + i
			if o.step != pgSteps+step {
				t.Fatal("step")
			}
			good, bad := ulBatch(g, o.m, s.c, clean[step], extra)
			if good.n != ulClean*pgLength {
				t.Fatal("training coverage")
			}
			stage.Clean.add(good)
			sampled += bad.n
			stage.NegativeNats += bad.loss
			stage.LR = ulLR(step)
			mustWiki(o.update(good.n, o.step, stage.LR, true))
		}
		if stage.Negative.Penalties != sampled {
			t.Fatal("penalties")
		}
		stage.TrainSeconds = time.Since(start).Seconds()
		// Give the two branches the same state header to check shared prefixes.
		path := fmt.Sprintf("%s%s-%04d.state", ulRoot, name, stage.Stop)
		id := sha256.Sum256([]byte("ul-1/" + run.Original + "/" + run.Order + "/" + run.Prompts))
		mustWiki(o.state(path, id, false))
		stage.State = pgHash(t, path)
		run.Blocks = append(run.Blocks, stage)
		fmt.Printf("%s %s %d bpc=%.6f penalties=%d train=%.1fs state=%.10s\n", time.Now().Format(time.RFC3339), name, stage.Stop, stage.Clean.bpc(), sampled, stage.TrainSeconds, stage.State)
	}
	qSave(t, ulRoot+name, o.m, s.c)
	run.Weight = pgHash(t, ulRoot+name+".safetensors")
	mustWiki(saveJSON(ulRoot+name+"-progress.json", run))
	fmt.Println("complete", name, run.Weight, time.Now().Format(time.RFC3339))
	return run
}

func ulPaired(t *testing.T, runs []ulRun) {
	if len(runs) != 3 {
		t.Fatal("arms")
	}
	for j, r := range runs {
		if r.Name != pgName(ulArms[j+1], runs[0].Seed) || r.Original != runs[0].Original || r.Order != runs[0].Order || r.Prompts != runs[0].Prompts || r.Seed != runs[0].Seed {
			t.Fatal("unpaired runs", r.Name)
		}
		for i, z := range r.Blocks {
			if z.Stop != (i+1)*256 || z.LR != ulLR(z.Stop-1) || z.Clean.N != 98304 || !finite(z.Clean.Bits) || !finite(z.NegativeNats) || z.Negative.Penalties != 2*(z.Negative.Used[0]+z.Negative.Used[1]) || len(z.State) != 64 {
				t.Fatal("interval", r.Name, i)
			}
			if (j == 0 && z.Negative != (ulMined{})) || (j > 0 && (len(z.Negative.Completions) != 64 || z.Negative.Unique != z.Negative.Candidates[0]+z.Negative.Candidates[1])) {
				t.Fatal("extra", r.Name, i)
			}
		}
	}
	a, b := runs[1].Blocks[0], runs[2].Blocks[0]
	if a.Negative != b.Negative || a.State != b.State || a.Clean != b.Clean || a.NegativeNats != b.NegativeNats {
		t.Fatal("first block must be identical")
	}
}

func TestRepLearnTrain(t *testing.T) {
	key := os.Getenv("LEARN_TRAIN")
	if key == "" {
		t.Skip("LEARN_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	if pgHash(t, ulRoot+"data.sha256") != ulDataHash {
		t.Fatal("inputs changed")
	}
	g := ulDevice(t)
	rows := pgRead(t, pgCodec(t), "train")
	for _, seed := range ulSeed(key) {
		origin, c, _ := pgChecked(t, pgName("Target", seed))
		s := pgStudy{c: c, seed: seed, order: pgOrderHash(pgOrder(rows, seed))}
		clean, prompts := ulBatches(rows, seed)
		var logs []ulRun
		for _, arm := range ulArms[1:] {
			logs = append(logs, ulTrainArm(t, g, origin, &s, clean, prompts, arm))
		}
		ulPaired(t, logs)
	}
}
