//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

var rsNew = []string{"Replay", "Span", "SpanReplay"}

type rsRun struct {
	ulRun
	Counts   [4][4]int
	Schedule [4]string
}

func rsLoadRun(t *testing.T, dir, name string) rsRun {
	t.Helper()
	var v rsRun
	pgJSON(dir+name+"-progress.json", &v)
	if name != v.Name || len(v.Blocks) != 4 || len(v.Weight) != 64 || v.Params != 999492 {
		t.Fatal(name)
	}
	for b, x := range v.Blocks {
		if x.Stop != (b+1)*256 || x.Clean.N != 256*384 || x.LR != ulLR(x.Stop-1) || len(v.Schedule[b]) != 64 || len(x.State) != 64 || !finite(x.NegativeNats) {
			t.Fatal("record", name, b)
		}
		n := 0
		for k, count := range v.Counts[b] {
			if k > b && count > 0 {
				t.Fatal("future block")
			}
			n += count
		}
		if n*2 != x.Negative.Penalties || n != 0 && n != 512 {
			t.Fatal("count", name, b)
		}
	}
	return v
}

func rsVerifyStart(t *testing.T, a, b ulInterval) {
	if a.State != b.State || a.Negative != b.Negative || a.Clean != b.Clean || a.NegativeNats != b.NegativeNats {
		t.Fatal("different first block")
	}
}
func rsTrain(t *testing.T, g *metalDevice, s *pgStudy, arm string, clean, openings [][][]symbol) rsRun {
	t.Helper()
	key := pgName(arm, s.seed)
	if !slices.Contains(rsNew, arm) {
		t.Fatal(arm)
	}
	start := pgName("Target", s.seed)
	prior := ulLoadRun(t, ulRoot, pgName("Refresh", s.seed))
	o, _ := s.restore(t, start, pgSteps)
	m, c, r := pgChecked(t, start)
	if o.m.count() != 999492 || prior.Original != r.WeightHash || prior.Order != pgOrderHash(clean) || prior.Prompts != pgOrderHash(openings) {
		t.Fatal("origin", key)
	}
	for _, k := range m.names {
		if !slices.Equal(o.m.w[k].x, m.w[k].x) {
			t.Fatal("weights", key, k)
		}
	}
	if _, err := os.Stat(rsRoot + key + "-progress.json"); err == nil {
		v := rsLoadRun(t, rsRoot, key)
		if v.Seed != s.seed || v.Original != prior.Original || v.Order != prior.Order || v.Prompts != prior.Prompts || v.Weight != pgHash(t, rsRoot+key+".safetensors") {
			t.Fatal("checkpoint", key)
		}
		fmt.Println("checked", key)
		return v
	}
	run := rsRun{ulRun: ulRun{Name: key, Seed: s.seed, Original: r.WeightHash, Order: prior.Order, Prompts: prior.Prompts, Params: m.count()}}
	id := sha256.Sum256([]byte("ul-1/" + run.Original + "/" + run.Order + "/" + run.Prompts))
	var history []rsQueue
	mine := rsMine
	if arm == "Replay" {
		mine = ulMine
	}
	for b := range 4 {
		startTime := time.Now()
		stage := ulInterval{Stop: (b + 1) * 256}
		source, info := mine(o.m, c, openings[b], s.seed, b)
		schedule, counts := rsMix(source, history, b)
		if arm != "Span" && info.Penalties > 0 {
			history = append(history, rsQueue{rows: source, block: b})
		}
		run.Counts[b] = counts
		run.Schedule[b] = crHash(schedule)
		stage.Negative = info
		stage.MineSeconds = time.Since(startTime).Seconds()
		startTime = time.Now()
		n := 0
		for j, bad := range schedule {
			step := 256*b + j
			if o.step != pgSteps+step {
				t.Fatal("step")
			}
			good, neg := ulBatch(g, o.m, c, clean[step], bad)
			stage.Clean.add(good)
			stage.NegativeNats += neg.loss
			n += neg.n
			stage.LR = ulLR(step)
			mustWiki(o.update(good.n, o.step, stage.LR, true))
		}
		stage.TrainSeconds = time.Since(startTime).Seconds()
		if n != info.Penalties {
			t.Fatal("penalties", n, info)
		}
		path := fmt.Sprintf("%s%s-%04d.state", rsRoot, key, stage.Stop)
		mustWiki(o.state(path, id, false))
		stage.State = pgHash(t, path)
		run.Blocks = append(run.Blocks, stage)
		if b == 0 && arm == "Replay" {
			rsVerifyStart(t, stage, prior.Blocks[0])
		}
		if b == 0 && arm == "SpanReplay" {
			rsVerifyStart(t, stage, rsLoadRun(t, rsRoot, pgName("Span", s.seed)).Blocks[0])
		}
		fmt.Printf("%s %s %d normal=%.6f generated=%v origin=%v %.1fs\n", time.Now().Format(time.RFC3339), key, stage.Stop, stage.Clean.bpc(), info.Candidates, counts, stage.TrainSeconds+stage.MineSeconds)
	}
	qSave(t, rsRoot+key, o.m, c)
	run.Weight = pgHash(t, rsRoot+key+".safetensors")
	mustWiki(saveJSON(rsRoot+key+"-progress.json", run))
	fmt.Println("complete", key, run.Weight, time.Now().Format(time.RFC3339))
	return rsLoadRun(t, rsRoot, key)
}

func TestRepSpanTrain(t *testing.T) {
	key := os.Getenv("SPAN_TRAIN")
	if key == "" {
		t.Skip("SPAN_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	g, c := ulDevice(t), pgCodec(t)
	mustWiki(os.MkdirAll(rsRoot, 0755))
	rows := pgRead(t, c, "train")
	for _, seed := range ulSeed(key) {
		s := pgStudy{c: c, seed: seed, order: pgOrderHash(pgOrder(rows, seed))}
		clean, prompts := ulBatches(rows, seed)
		for _, arm := range rsNew {
			rsTrain(t, g, &s, arm, clean, prompts)
		}
	}
}
