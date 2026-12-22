//go:build darwin && cgo && metal

package train

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Leave the original trial and its size grid unchanged. Try smaller
// counts only if even the smallest original reduction failed both-domain
// acceptance. The criterion, rankings and calibration examples stay fixed.
func (s *pgStudy) finePrune(o *optimizer, idx, matched int) (*optimizer, pgChange) {
	control := matched > 0 && matched < 8
	coarse := matched
	if control {
		coarse = 0
	}
	slim, ev := s.prune(o, idx, coarse)
	if matched == 0 || slim.m.f < o.m.f {
		return slim, ev
	}
	guard := s.cal[(2*idx+1)*pgBatches : (2*idx+2)*pgBatches]
	tries := []int{4, 2, 1}
	if control {
		if !slices.Contains(tries, matched) {
			panic("wrong fine count")
		}
		tries = []int{matched}
	}
	for _, n := range tries {
		begin := time.Now()
		trial := pgResize(o, ev.Rank.keep(n), o.m.f-n, 0)
		ev.Cost += time.Since(begin).Seconds()
		tick := time.Now()
		v := pgMeasure(s.g, trial.m, s.c, guard)
		seconds := time.Since(tick).Seconds()
		if control {
			ev.Audit += seconds
		} else {
			ev.Cost += seconds
		}
		ev.Tried = append(ev.Tried, pgAttempt{n, v})
		if control || pgAccept(ev.Guard, v) {
			ev.After = trial.m.f
			return trial, ev
		}
	}
	return o, ev
}

func TestPruneGrowFineCheck(t *testing.T) {
	if os.Getenv("PG_FINE_CHECK") != "1" {
		t.Skip("PG_FINE_CHECK=1")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	s := pgStudy{g: loopDevice(t), c: c, seed: 42}
	seq := c.encode(string(c.letters[100:109]))
	for _, f := range []int{124, 126, 127, 188, 190, 191, 252, 254, 255} {
		a, b := pgInit(c, 12, f), pgInit(c, 12, f)
		cpu := c.reference(a, seq)
		gpu, e := s.g.pixelBatch(b, c, [][]symbol{seq}, true)
		mustWiki(e)
		d, g, _ := compareMetal(t, a, b, cpu, gpu)
		fmt.Printf("f=%d loss=%.9g grad=%.9g\n", f, d, g)
	}
	s.cal = pgOrder(pgRead(t, c, "cal"), 0)
	s.order = pgOrderHash(pgOrder(pgRead(t, c, "train"), 42))
	o, _ := s.restore(t, pgName("Shared", 42), 2048)
	fine, ev := s.finePrune(o, 0, -1)
	if len(ev.Tried) < 3 {
		t.Fatal("coarse trial did not reproduce")
	}
	for _, a := range ev.Tried {
		fmt.Printf("drop=%d delta %.8f %.8f\n", a.Dropped, a.Loss[0].bpc()-ev.Guard[0].bpc(), a.Loss[1].bpc()-ev.Guard[1].bpc())
	}
	fmt.Println("actual width", fine.m.f)
	control, other := s.finePrune(o, 0, ev.Before-ev.After)
	if control.m.f != fine.m.f || other.Guard != ev.Guard {
		t.Fatal("unmatched")
	}
	if len(other.Tried) > 0 {
		v := other.Tried[0].Loss
		fmt.Printf("matched random delta %.8f %.8f\n", v[0].bpc()-other.Guard[0].bpc(), v[1].bpc()-other.Guard[1].bpc())
	}
}

// Branch from the checkpoint immediately before the first skipped cut.
// Do not treat a reused trajectory as an additional independent seed.
func (s *pgStudy) fineBranch(t *testing.T, main pgLog, start int, counts map[int]int) pgLog {
	arm := "Fine"
	if counts != nil {
		arm = "FineRandom"
	}
	key := pgName(arm, s.seed)
	from, step := main.Name, start
	for i := pgSteps; i > start; i -= 1024 {
		if _, e := os.Stat(pgLogPath(key, i) + ".log.json"); e == nil {
			from, step = key, i
			break
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
	if start == 2048 && step == start {
		from = pgName("Shared", s.seed)
	}
	o, r := s.restore(t, from, step)
	r.Name = key
	fmt.Printf("%s %s reuse=%s step=%d\n", time.Now().Format(time.RFC3339), key, from, step)
	for o.step < pgSteps {
		var ev pgChange
		switch n := o.step; n {
		case 2048, 5120, 8192:
			matched := -1
			if counts != nil {
				var ok bool
				matched, ok = counts[n]
				if !ok {
					t.Fatal("no matching trial")
				}
			}
			o, ev = s.finePrune(o, (n-2048)/3072, matched)
		case 3072, 6144, 9216:
			o, ev = s.grow(t, o, n/3072-1)
		}
		if ev.Operation != "" {
			fmt.Printf("%s %d %s %d -> %d in %.3fs\n", r.Name, ev.Step, ev.Operation, ev.Before, ev.After, ev.Cost)
			for _, a := range ev.Tried {
				fmt.Printf("drop %d delta %.7f %.7f\n", a.Dropped, a.Loss[0].bpc()-ev.Guard[0].bpc(), a.Loss[1].bpc()-ev.Guard[1].bpc())
			}
			r.Changes = append(r.Changes, ev)
			s.evaluate(&r, o, ev.Operation)
		}
		for range 4 {
			s.trainBlock(t, &r, o)
		}
		r.Step, r.F = o.step, o.m.f
		s.evaluate(&r, o, "trained")
		path := pgLogPath(key, o.step)
		mustWiki(o.state(path+".state", pgIdentity(key, r), false))
		mustWiki(saveJSON(path+".log.json", r))
	}
	if r.F != 320 || len(r.Changes) != 6 || len(r.Intervals) != 48 {
		t.Fatal("wrong final path")
	}
	qSave(t, pgRoot+key, o.m, s.c)
	r.WeightHash = pgHash(t, pgRoot+key+".safetensors")
	if start == pgSteps && r.WeightHash != main.WeightHash {
		t.Fatal("shared checkpoint changed")
	}
	mustWiki(saveJSON(pgRoot+key+"-progress.json", r))
	fmt.Println("complete", key, r.Step, o.m.count(), time.Now().Format(time.RFC3339))
	return r
}

func pgReadLog(t *testing.T, name string) pgLog {
	var r pgLog
	b, e := os.ReadFile(pgRoot + name + "-progress.json")
	mustWiki(e)
	mustWiki(json.Unmarshal(b, &r))
	if r.Name != name || r.Step != pgSteps || r.WeightHash != pgHash(t, pgRoot+name+".safetensors") {
		t.Fatal("log identity", name)
	}
	return r
}

func TestPruneGrowFine(t *testing.T) {
	key := os.Getenv("PG_FINE")
	if key == "" {
		t.Skip("PG_FINE=42,77,123")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	s := pgStudy{c: c, g: loopDevice(t), cal: pgOrder(pgRead(t, c, "cal"), 0), dev: pgOrder(pgRead(t, c, "dev"), 0)}
	rows := pgRead(t, c, "train")
	for _, k := range strings.Split(key, ",") {
		seed := qInt(k)
		if !slices.Contains(pgSeeds, seed) {
			t.Fatal("unknown seed")
		}
		s.seed = seed
		s.train = pgOrder(rows, seed)
		s.order = pgOrderHash(s.train)
		ref := pgReadLog(t, pgName("PruneGrow", seed))
		start := pgSteps
		for _, ev := range ref.Changes {
			if ev.Operation == "prune" && ev.Before == ev.After {
				start = ev.Step
				break
			}
		}
		fine := s.fineBranch(t, ref, start, nil)
		counts := map[int]int{}
		for _, ev := range fine.Changes {
			if ev.Operation == "prune" {
				counts[ev.Step] = ev.Before - ev.After
			}
		}
		rand := pgReadLog(t, pgName("Random", seed))
		s.fineBranch(t, rand, start, counts)
	}
}
