//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	mpDigest = "9be140d662b765388121f331c01c86e43c80fcda024f3bc0e87afc5916bf02ce"
	mpBlock  = 2048
)

var mpArms = []string{"Base", "Again", "New"}

type mpLog struct {
	Name, Original, OldOrder, Order, Manifest, Weight string
	Seed, Params                                      int
	Checks                                            []mpCheck
}
type mpCheck struct {
	Stop    int
	State   string
	Dev     pgLoss
	Windows []pgWindow
}

func mpRead(t *testing.T, c pixelCodec, split string) [2][][]symbol {
	path := mpRoot + "data.sha256"
	if pgHash(t, path) != mpDigest {
		t.Fatal("unexpected manifest")
	}
	sums, err := os.ReadFile(path)
	mustWiki(err)
	n := 128
	if split == "New" {
		n = mpN
	} else if split != "test" && split != "reserve" {
		t.Fatal("unknown split")
	}
	var out [2][][]symbol
	for doc, name := range pgDocs {
		src := mpRoot + name + "-" + split + ".jsonl"
		if !strings.Contains(string(sums), pgHash(t, src)+"  "+src+"\n") {
			t.Fatal("changed data", src)
		}
		rnRead(src, func(v namesExcerpt) {
			z := c.encode(v.Text)
			if len(z) != 65 || slices.ContainsFunc(z, func(v symbol) bool { return v[0] < 256 }) || pgText(c, z) != v.Text {
				t.Fatal("encoding", v.Source, v.Offset)
			}
			out[doc] = append(out[doc], z)
		})
		if len(out[doc]) != n {
			t.Fatal("wrong size", name, split)
		}
	}
	return out
}

// Additional step is one-based. Preserve both endpoints of the ramp
// and the final LR irrespective of checkpoint or validation frequency.
func mpLR(step int) float64 {
	if step < 1 || step > pgSteps {
		panic("step")
	}
	if step <= 512 {
		return .000070 + .000280*float64(step-1)/511
	}
	return .000035 + .0001575*(1+math.Cos(math.Pi*float64(step-512)/(pgSteps-512)))
}
func TestMoreProseSchedule(t *testing.T) {
	if math.Abs(mpLR(1)-.000070) > 1e-15 || math.Abs(mpLR(512)-.000350) > 1e-15 || math.Abs(mpLR(pgSteps)-.000035) > 1e-15 {
		t.Fatal("schedule")
	}
	for i := 2; i <= pgSteps; i++ {
		if (i <= 512) != (mpLR(i) > mpLR(i-1)) {
			t.Fatal(i)
		}
	}
}

func (r mpLog) id() [32]byte {
	return sha256.Sum256([]byte(strings.Join([]string{"more-prose-1", r.Name, r.Original, r.OldOrder, r.Order, r.Manifest}, "/")))
}
func (r mpLog) validate(t *testing.T, complete bool) {
	if r.Manifest != mpDigest || !slices.Contains(pgSeeds, r.Seed) || r.Params != 999492 || len(r.Original) != 64 || len(r.OldOrder) != 64 || len(r.Order) != 64 || r.Order == r.OldOrder ||
		(r.Name != pgName("Again", r.Seed) && r.Name != pgName("New", r.Seed)) || len(r.Checks) > pgSteps/mpBlock ||
		complete && (len(r.Checks) != pgSteps/mpBlock || len(r.Weight) != 64) {
		t.Fatal("wrong study state", r.Name)
	}
	for j, z := range r.Checks {
		if len(z.State) != 64 || z.Stop != (j+1)*mpBlock || len(z.Windows) != mpBlock/256 {
			t.Fatal("checkpoint", r.Name, j)
		}
		for _, v := range z.Dev {
			if v.N != 64*64 || v.Hits < 0 || v.Hits > v.N || !finite(v.Bits) || v.Bits <= 0 {
				t.Fatal("validation", r.Name, j)
			}
		}
		for i, w := range z.Windows {
			if w.Width != 320 || w.Params != r.Params || w.Stop != j*mpBlock+256*(i+1) || w.LR != mpLR(w.Stop) || !finite(w.Seconds) || w.Seconds <= 0 ||
				w.Train.N != 256*512 || w.Train.Hits < 0 || w.Train.Hits > w.Train.N || w.Train.Bits <= 0 || !finite(w.Train.Bits) {
				t.Fatal("step totals", r.Name, j, i)
			}
		}
	}
}
func mpLoadRun(t *testing.T, root, name string) mpLog {
	b, e := os.ReadFile(root + name + "-progress.json")
	mustWiki(e)
	var r mpLog
	mustWiki(json.Unmarshal(b, &r))
	if r.Name != name {
		t.Fatal("wrong name")
	}
	r.validate(t, true)
	return r
}

func mpStep(t *testing.T, s *pgStudy, o *optimizer, r *mpLog) {
	start := len(r.Checks) * mpBlock
	z := mpCheck{Stop: start + mpBlock}
	if o.step != pgSteps+start {
		t.Fatal("update", o.step, start)
	}
	for lo := start; lo < z.Stop; lo += 256 {
		w := pgWindow{Stop: lo + 256, Width: o.m.f, Params: o.m.count(), LR: mpLR(lo + 256)}
		timer := time.Now()
		for j := lo; j < w.Stop; j++ {
			score, e := s.g.pixelBatch(o.m, s.c, s.train[j], true)
			mustWiki(e)
			if score.n != 512 || o.step != pgSteps+j {
				t.Fatal("teacher count or age")
			}
			w.Train.add(score)
			mustWiki(o.update(score.n, o.step, mpLR(j+1), true))
		}
		w.Seconds = time.Since(timer).Seconds()
		z.Windows = append(z.Windows, w)
		fmt.Printf("%s %s %d train=%.6f lr=%.8g %.2fs\n", time.Now().Format(time.RFC3339), r.Name, w.Stop, w.Train.bpc(), w.LR, w.Seconds)
	}
	z.Dev = pgMeasure(s.g, o.m, s.c, s.dev)
	path := fmt.Sprintf("%s%s-%05d.state", mpRoot, r.Name, z.Stop)
	mustWiki(o.state(path, r.id(), false))
	z.State = pgHash(t, path)
	r.Checks = append(r.Checks, z)
	r.validate(t, false)
	mustWiki(saveJSON(mpRoot+r.Name+"-partial.json", *r))
	fmt.Printf("%s %s step=%d dev=%.6f wiki=%.6f book=%.6f state=%.10s\n", time.Now().Format(time.RFC3339), r.Name, z.Stop, z.Dev.bpc(), z.Dev[0].bpc(), z.Dev[1].bpc(), z.State)
}

func mpRun(t *testing.T, s *pgStudy, arm string, base *model, old pgLog) mpLog {
	o, _ := s.restore(t, pgName("Target", s.seed), pgSteps)
	for _, name := range base.names {
		if !slices.Equal(o.m.w[name].x, base.w[name].x) {
			t.Fatal("starting weights", name)
		}
	}
	r := mpLog{Name: pgName(arm, s.seed), Original: old.WeightHash, OldOrder: s.order, Order: pgOrderHash(s.train), Manifest: mpDigest, Seed: s.seed, Params: o.m.count()}
	r.validate(t, false)
	if old.Order != r.OldOrder || len(s.train) != pgSteps {
		t.Fatal("base order")
	}
	if _, e := os.Stat(mpRoot + r.Name + "-progress.json"); e == nil {
		cached := mpLoadRun(t, mpRoot, r.Name)
		if r.id() != cached.id() || cached.Weight != pgHash(t, mpRoot+r.Name+".safetensors") {
			t.Fatal("changed final", r.Name)
		}
		fmt.Println("checked", r.Name)
		return cached
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(mpRoot + r.Name + "-partial.json"); e == nil {
		var partial mpLog
		mustWiki(json.Unmarshal(b, &partial))
		partial.validate(t, false)
		if partial.id() != r.id() || len(partial.Checks) == 0 {
			t.Fatal("changed run")
		}
		z := partial.Checks[len(partial.Checks)-1]
		path := fmt.Sprintf("%s%s-%05d.state", mpRoot, r.Name, z.Stop)
		if pgHash(t, path) != z.State {
			t.Fatal("checkpoint digest", path)
		}
		mustWiki(o.state(path, r.id(), true))
		if o.step != pgSteps+z.Stop {
			t.Fatal("bad age")
		}
		r = partial
		fmt.Println("resumed", r.Name, z.Stop)
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	fmt.Printf("%s start %s order=%.12s from=%.12s global_step=%d\n", time.Now().Format(time.RFC3339), r.Name, r.Order, r.Original, o.step)
	for len(r.Checks) < pgSteps/mpBlock {
		mpStep(t, s, o, &r)
	}
	if o.step != 2*pgSteps {
		t.Fatal("update count")
	}
	qSave(t, mpRoot+r.Name, o.m, s.c)
	r.Weight = pgHash(t, mpRoot+r.Name+".safetensors")
	r.validate(t, true)
	mustWiki(saveJSON(mpRoot+r.Name+"-progress.json", r))
	fmt.Printf("%s complete %s %s\n", time.Now().Format(time.RFC3339), r.Name, r.Weight)
	return r
}

func TestMoreProseTrain(t *testing.T) {
	key := os.Getenv("PROSE_TRAIN")
	if key == "" {
		t.Skip("PROSE_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	c, g := pgCodec(t), loopDevice(t)
	dev := pgOrder(pgRead(t, c, "dev"), 0)
	prior, novel := pgRead(t, c, "train"), mpRead(t, c, "New")
	for _, seed := range ulSeed(key) {
		m, codec, original := pgChecked(t, pgName("Target", seed))
		s := pgStudy{g: g, c: codec, dev: dev, seed: seed, order: pgOrderHash(pgOrder(prior, seed))}
		var order string
		for j, arm := range mpArms[1:] {
			rows := prior
			if j == 1 {
				rows = novel
			}
			s.train = pgOrder(rows, seed+1000000)
			done := mpRun(t, &s, arm, m, original)
			if done.Order == order {
				t.Fatal("duplicate schedules")
			}
			order = done.Order
		}
	}
}
