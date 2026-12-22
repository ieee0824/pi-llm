//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

type crRun struct {
	ulRun
	Scenes  string
	Answers [4]pgRate
}

func crQuestions(c pixelCodec, h crGroup) ([][]symbol, []int) {
	var rows [][]symbol
	var ctx []int
	for i := range 4 {
		q := c.encode(h.prompt(i))
		ctx = append(ctx, len(q))
		rows = append(rows, append(q, c.encode(h.answer(i)+namesStop)...))
	}
	return rows, ctx
}

// Sum the natural and answer CE gradients, then add the same UL rows
// used in the repetition-only study. The 384 ordinary tokens stay the
// normalization denominator, even when answer supervision is present.
func crBatch(g *metalDevice, m *model, c pixelCodec, clean [][]symbol, h crGroup, extra []ulNegative) (metrics, metrics, metrics) {
	if len(clean) != ulClean || len(extra) != 0 && len(extra) != ulNeg/2 {
		panic("batch size")
	}
	questions, mask := crQuestions(c, h)
	all := append(slices.Clone(clean), questions...)
	ctx := make([]int, len(clean), len(all)+len(extra))
	for i := range ctx {
		ctx[i] = 1
	}
	ctx = append(ctx, mask...)
	labels := slices.Clone(all)
	for _, neg := range extra {
		all = append(all, neg.Input)
		labels = append(labels, neg.Labels)
		ctx = append(ctx, 1)
	}
	r, err := g.pixelTargets(m, c, all, labels, ctx, true)
	mustWiki(err)
	var good, answer, neg metrics
	for i := range g.rows {
		x := g.mem[g.labels+i]
		if x >= 0 {
			dst := &good
			if i >= ulClean*g.length {
				dst = &answer
			}
			dst.n++
			dst.loss += float64(g.mem[g.losses+i])
			dst.hits += int(g.mem[g.hits+i])
		} else if x < -1.5 {
			neg.n++
			neg.loss += float64(g.mem[g.losses+i]) / ulWeight
		}
	}
	if r.n != good.n+answer.n || good.n != ulClean*pgLength || answer.n != 4*(len([]rune(h.Names[0]))+1) || neg.n != 2*len(extra) || !finite(neg.loss) || neg.loss < 0 {
		panic("misaligned CE or UL labels")
	}
	return good, answer, neg
}

func TestContextReuseLoss(t *testing.T) {
	if os.Getenv("REUSE_CHECK") != "1" {
		t.Skip("REUSE_CHECK=1")
	}
	t.Chdir("../..")
	c, g := pgCodec(t), ulDevice(t)
	clean := pgRead(t, c, "train")[0][:ulClean]
	a, b, r := pgInit(c, 773, 320), pgInit(c, 773, 320), pgInit(c, 773, 320)
	groups := crMaterial("train")
	// The independent Go references each clear gradients. Sum them only
	// after both complete so a prefix/answer shift cannot pass this check.
	for _, h := range []crGroup{groups[0], groups[510], groups[899]} {
		for _, extra := range [][]ulNegative{nil, {ulMark(clean[1], 17, 26), ulMark(clean[3], 50, 63)}} {
			ref, neg := ulReference(a, c, clean, extra)
			x, prefix := crQuestions(c, h)
			ans := namesRefGrad(r, c, x, x, prefix)
			for _, k := range a.names {
				for i, v := range r.w[k].g {
					a.w[k].g[i] += v
				}
			}
			pos, answer, pen := crBatch(g, b, c, clean, h, extra)
			if ans.n != answer.n || math.Abs(ans.loss-answer.loss) > 0.001 || neg.n != pen.n || math.Abs(neg.loss-pen.loss) > 0.00002 {
				t.Fatal(h, ans, answer, neg, pen)
			}
			_, ratio, _ := compareMetal(t, a, b, ref, pos)
			if !(ratio < 0.0001) {
				t.Fatal("gradient")
			}
			fmt.Printf("type=%s normal=%d answer=%d negative=%d grad_rel=%.9g\n", h.Kind, pos.n, answer.n, pen.n, ratio)
		}
	}
}

func crReadRun(t *testing.T, dir, name string) crRun {
	t.Helper()
	var r crRun
	pgJSON(dir+name+"-progress.json", &r)
	if r.Name != name || r.Params != 999492 || len(r.Weight) != 64 || len(r.Blocks) != 4 || r.Scenes != crHash(crOrder(r.Seed)) {
		t.Fatal("progress", name)
	}
	for i, b := range r.Blocks {
		// Each block is balanced with one fourth one-character names.
		if b.Stop != (i+1)*256 || r.Answers[i].N != 256*11 || b.Clean.N != 256*384 || b.LR != ulLR(b.Stop-1) || len(b.State) != 64 || !finite(b.NegativeNats) {
			t.Fatal("unexpected training counts", name, i)
		}
	}
	return r
}

func crTrain(t *testing.T, g *metalDevice, s *pgStudy, arm string, clean, openings [][][]symbol, order []crGroup) crRun {
	t.Helper()
	key := pgName(arm, s.seed)
	if arm != "Role" && arm != "Joint" {
		t.Fatal("arm")
	}
	start := pgName("Target", s.seed)
	old := ulLoadRun(t, ulRoot, pgName("Refresh", s.seed))
	o, _ := s.restore(t, start, pgSteps)
	m, c, r := pgChecked(t, start)
	if o.m.count() != 999492 || old.Original != r.WeightHash || old.Order != pgOrderHash(clean) || old.Prompts != pgOrderHash(openings) {
		t.Fatal("origin", key)
	}
	for _, k := range m.names {
		if !slices.Equal(o.m.w[k].x, m.w[k].x) {
			t.Fatal("weights", k)
		}
	}
	if _, err := os.Stat(crRoot + key + "-progress.json"); err == nil {
		u := crReadRun(t, crRoot, key)
		if u.Original != old.Original || u.Order != old.Order || u.Prompts != old.Prompts || u.Weight != pgHash(t, crRoot+key+".safetensors") {
			t.Fatal("checkpoint", key)
		}
		fmt.Println("checked", key)
		return u
	}
	run := crRun{ulRun: ulRun{Name: key, Seed: s.seed, Original: r.WeightHash, Order: old.Order, Prompts: old.Prompts, Params: m.count()}, Scenes: crHash(order)}
	id := sha256.Sum256([]byte("cr-1/" + run.Original + "/" + run.Order + "/" + run.Prompts + "/" + run.Scenes))
	for b := range 4 {
		stage := ulInterval{Stop: (b + 1) * 256}
		extra := make([][]ulNegative, 256)
		if arm == "Joint" {
			z := time.Now()
			extra, stage.Negative = ulMine(o.m, c, openings[b], s.seed, b)
			stage.MineSeconds = time.Since(z).Seconds()
			if b == 0 && stage.Negative != old.Blocks[0].Negative {
				t.Fatal("different initial negatives")
			}
		}
		z := time.Now()
		n := 0
		for j, bad := range extra {
			step := b*256 + j
			if o.step != pgSteps+step {
				t.Fatal("step")
			}
			good, answers, pen := crBatch(g, o.m, c, clean[step], order[step], bad)
			stage.Clean.add(good)
			run.Answers[b].add(answers)
			stage.NegativeNats += pen.loss
			n += pen.n
			stage.LR = ulLR(step)
			mustWiki(o.update(good.n, o.step, stage.LR, true))
		}
		if n != stage.Negative.Penalties {
			t.Fatal("penalties")
		}
		stage.TrainSeconds = time.Since(z).Seconds()
		path := fmt.Sprintf("%s%s-%04d.state", crRoot, key, stage.Stop)
		mustWiki(o.state(path, id, false))
		stage.State = pgHash(t, path)
		run.Blocks = append(run.Blocks, stage)
		fmt.Printf("%s %s %d natural=%.6f answer=%.6f negative=%v %.2fs\n", time.Now().Format(time.RFC3339), key, stage.Stop, stage.Clean.bpc(), run.Answers[b].bpc(), stage.Negative.Candidates, stage.MineSeconds+stage.TrainSeconds)
	}
	qSave(t, crRoot+key, o.m, c)
	run.Weight = pgHash(t, crRoot+key+".safetensors")
	mustWiki(saveJSON(crRoot+key+"-progress.json", run))
	fmt.Println("complete", key, run.Weight, time.Now().Format(time.RFC3339))
	return crReadRun(t, crRoot, key)
}

func TestContextReuseTrain(t *testing.T) {
	key := os.Getenv("REUSE_TRAIN")
	if key == "" {
		t.Skip("REUSE_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	g, c := ulDevice(t), pgCodec(t)
	crValidate(t, c)
	mustWiki(os.MkdirAll(crRoot, 0755))
	rows := pgRead(t, c, "train")
	for _, seed := range ulSeed(key) {
		s := pgStudy{c: c, seed: seed, order: pgOrderHash(pgOrder(rows, seed))}
		clean, prompts := ulBatches(rows, seed)
		groups := crOrder(seed)
		a := crTrain(t, g, &s, "Role", clean, prompts, groups)
		b := crTrain(t, g, &s, "Joint", clean, prompts, groups)
		if a.Scenes != b.Scenes || a.Order != b.Order || a.Original != b.Original || a.Prompts != b.Prompts {
			t.Fatal("order")
		}
	}
}
