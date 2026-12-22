//go:build darwin && cgo && metal

package train

import (
	"bufio"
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

const pgDigest = "5ba55d6c49b4d853a4ce36cbe94ae8c46a42104ea549e360793924de9080c678"

var pgArms = []string{"Small", "Target", "Grow", "PruneGrow", "Random"}
var pgSeeds = []int{42, 77, 123}

func pgRead(t *testing.T, c pixelCodec, split string) [2][][]symbol {
	t.Helper()
	var rows [2][][]symbol
	path := pgRoot + "data.sha256"
	if pgHash(t, path) != pgDigest {
		t.Fatal("unexpected data manifest")
	}
	sum, e := os.ReadFile(path)
	mustWiki(e)
	for j, doc := range pgDocs {
		p := pgPath(doc, split)
		if !strings.Contains(string(sum), pgHash(t, p)+"  "+p+"\n") {
			t.Fatal("data changed", p)
		}
		f, e := os.Open(p)
		mustWiki(e)
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			var r namesExcerpt
			mustWiki(json.Unmarshal(scanner.Bytes(), &r))
			seq := c.encode(r.Text)
			if len(seq) != pgLength+1 || slices.ContainsFunc(seq, func(z symbol) bool { return z[0] < 256 }) {
				t.Fatal("unknown character", p)
			}
			rows[j] = append(rows[j], seq)
		}
		mustWiki(scanner.Err())
		mustWiki(f.Close())
		if len(rows[j]) != pgQuantity(split) {
			t.Fatal("count", p)
		}
	}
	return rows
}

// A batch always contains four excerpts from each source. All conditions
// share the same shuffled material for a given initialization seed.
func pgOrder(rows [2][][]symbol, seed int) [][][]symbol {
	n := len(rows[0])
	if n == 0 || len(rows[1]) != n || n%pgHalf != 0 {
		panic("unbalanced data")
	}
	out := make([][][]symbol, n/pgHalf)
	rng := rand.New(rand.NewPCG(20261221, uint64(seed)))
	for _, corpus := range rows {
		order := rng.Perm(n)
		for i, k := range order {
			if seed == 0 {
				k = i
			}
			out[i/pgHalf] = append(out[i/pgHalf], corpus[k])
		}
	}
	return out
}

type pgRate struct {
	N, Hits int
	Bits    float64
}

func (x pgRate) bpc() float64 { return x.Bits / float64(x.N) }
func (x *pgRate) add(y metrics) {
	x.N += y.n
	x.Hits += y.hits
	x.Bits += y.loss / math.Ln2
}

type pgLoss [2]pgRate

func (v pgLoss) bpc() float64 {
	return (v[0].Bits + v[1].Bits) / float64(v[0].N+v[1].N)
}
func pgMeasure(g *metalDevice, m *model, c pixelCodec, batches [][][]symbol) pgLoss {
	var r pgLoss
	for _, batch := range batches {
		met, e := g.pixelBatch(m, c, batch, false)
		mustWiki(e)
		if met.n != 2*pgHalf*pgLength {
			panic("wrong labels")
		}
		for s := range r {
			start := s * pgHalf * pgLength
			for j := start; j < start+pgHalf*pgLength; j++ {
				r[s].N++
				r[s].Hits += int(g.mem[g.hits+j])
				r[s].Bits += float64(g.mem[g.losses+j]) / math.Ln2
			}
		}
	}
	return r
}

type pgWindow struct {
	Stop, Width, Params int
	LR, Seconds         float64
	Train               pgRate
}
type pgCheck struct {
	Step, Width int
	Phase       string
	Dev         pgLoss
}
type pgAttempt struct {
	Dropped int
	Loss    pgLoss
}
type pgChange struct {
	Step, Before, After int
	Operation           string
	Cost, Audit         float64
	Guard               pgLoss
	Tried               []pgAttempt
	Importance          pgScores
	Rank                pgIndices
	IdentityMax         float64
}
type pgLog struct {
	Name, Order, WeightHash string
	Seed, Step, F           int
	Intervals               []pgWindow
	Checks                  []pgCheck
	Changes                 []pgChange
}

func pgLR(step int) float64 {
	if step <= 256 {
		return .0007 * float64(step) / 256
	}
	return .00007 + .000315*(1+math.Cos(math.Pi*float64(step-256)/(pgSteps-256)))
}

func pgAccept(base, after pgLoss) bool {
	for i := range base {
		if base[i].N == 0 || after[i].N != base[i].N || !(after[i].bpc()-base[i].bpc() <= .03) {
			return false
		}
	}
	return true
}

func pgDrops(f int) []int {
	n := f / 8
	var counts []int
	for n >= 8 {
		counts = append(counts, n)
		n = (n / 2) / 8 * 8
	}
	return counts
}

type pgStudy struct {
	c               pixelCodec
	g               *metalDevice
	cal, dev, train [][][]symbol
	seed            int
	order           string
}

func (s *pgStudy) prune(o *optimizer, idx, matched int) (*optimizer, pgChange) {
	// matched = -1 for low-impact selection, otherwise Random follows
	// exactly the accepted count, including skipped pruning windows.
	m, g, c := o.m, s.g, s.c
	r := pgChange{Step: o.step, Before: m.f, After: m.f, Operation: "prune"}
	start := time.Now()
	selection := s.cal[2*idx*pgBatches : (2*idx+1)*pgBatches]
	guard := s.cal[(2*idx+1)*pgBatches : (2*idx+2)*pgBatches]
	scores := pgNewScores(m.f)
	tries := pgDrops(m.f)
	if matched < 0 {
		for _, batch := range selection {
			met, e := g.pixelBatch(m, c, batch, true)
			mustWiki(e)
			if met.n != pgHalf*2*pgLength {
				panic("wrong calibration size")
			}
			scores.add(m, 1/float64(met.n*pgBatches))
		}
		r.Importance = scores
		r.Rank = scores.rank(0)
	} else {
		if matched != 0 && !slices.Contains(tries, matched) {
			panic("invalid control size")
		}
		r.Rank = scores.rank(100*s.seed + idx + 1)
		tries = nil
		if matched > 0 {
			tries = []int{matched}
		}
	}
	selectSec := time.Since(start).Seconds()
	r.Guard = pgMeasure(g, m, c, guard)
	var slim *optimizer
	for _, drop := range tries {
		tick := time.Now()
		candidate := pgResize(o, r.Rank.keep(drop), m.f-drop, 0)
		selectSec += time.Since(tick).Seconds()
		loss := pgMeasure(g, candidate.m, c, guard)
		r.Tried = append(r.Tried, pgAttempt{drop, loss})
		if matched >= 0 || pgAccept(r.Guard, loss) {
			slim = candidate
			break
		}
	}
	if slim == nil {
		slim = o
	}
	r.After = slim.m.f
	r.Cost = time.Since(start).Seconds()
	if matched >= 0 {
		r.Audit = r.Cost - selectSec
		r.Cost = selectSec
	}
	return slim, r
}

func (s *pgStudy) grow(t *testing.T, o *optimizer, idx int) (*optimizer, pgChange) {
	f := 192 + 64*idx
	r := pgChange{Step: o.step, Before: o.m.f, After: f, Operation: "grow"}
	start := time.Now()
	next := pgGrow(o, f, 100000+100*s.seed+idx)
	r.Cost = time.Since(start).Seconds()
	tick := time.Now()
	d, n := growthDiff(s.c, o.m, next.m, string(s.c.letters[:16]))
	r.Audit = time.Since(tick).Seconds()
	if d != 0 || n != 0 {
		t.Fatalf("growth changed logits: max %.9g, argmax %d", d, n)
	}
	r.IdentityMax = d
	return next, r
}

func pgName(arm string, seed int) string { return fmt.Sprintf("%s-%d", arm, seed) }

func pgIdentity(name string, log pgLog) [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("prunegrow-v1:%s:%s:%s:%d:%d", name, pgDigest, log.Order, log.Step, log.F)))
}

func pgLogPath(name string, step int) string {
	return fmt.Sprintf("%s%s/%05d", pgRoot, name, step)
}

func (s *pgStudy) restore(t *testing.T, name string, step int) (*optimizer, pgLog) {
	prefix := pgLogPath(name, step)
	b, e := os.ReadFile(prefix + ".log.json")
	mustWiki(e)
	var r pgLog
	mustWiki(json.Unmarshal(b, &r))
	if r.Name != name || r.Order != s.order || r.Seed != s.seed || r.Step != step || r.F < 8 || r.F > 320 {
		t.Fatal("wrong phase", name, step)
	}
	o := newOptimizer(pgInit(s.c, s.seed, r.F))
	mustWiki(o.state(prefix+".state", pgIdentity(name, r), true))
	if o.step != step {
		t.Fatal("state restart", o.step, step)
	}
	return o, r
}

func (s *pgStudy) evaluate(r *pgLog, o *optimizer, phase string) {
	score := pgMeasure(s.g, o.m, s.c, s.dev)
	r.Checks = append(r.Checks, pgCheck{o.step, o.m.f, phase, score})
	fmt.Printf("%s %s step=%d f=%d %s dev=%.6f wiki=%.6f book=%.6f\n", time.Now().Format(time.RFC3339), r.Name, o.step, o.m.f, phase, score.bpc(), score[0].bpc(), score[1].bpc())
}
func (s *pgStudy) trainBlock(t *testing.T, r *pgLog, o *optimizer) {
	stop := o.step + 256
	v := pgWindow{Stop: stop, Width: o.m.f, Params: o.m.count(), LR: pgLR(stop)}
	start := time.Now()
	for o.step < stop {
		met, e := s.g.pixelBatch(o.m, s.c, s.train[o.step], true)
		mustWiki(e)
		if met.n != 512 {
			t.Fatal("teacher coverage")
		}
		v.Train.add(met)
		mustWiki(o.update(met.n, o.step, pgLR(o.step+1), true))
	}
	v.Seconds = time.Since(start).Seconds()
	r.Intervals = append(r.Intervals, v)
	fmt.Printf("%s %s %d f=%d train=%.5f %.2fs\n", time.Now().Format(time.RFC3339), r.Name, stop, o.m.f, v.Train.bpc(), v.Seconds)
}

func (s *pgStudy) run(t *testing.T, arm string, paired map[int]int) pgLog {
	name := pgName(arm, s.seed)
	shared := arm == "Shared"
	start, end := 0, pgSteps
	if shared {
		end = 2048
	} else if arm != "Target" {
		start = 2048
	}
	var o *optimizer
	var r pgLog
	for i := end; i > start; i -= 1024 {
		if _, e := os.Stat(pgLogPath(name, i) + ".log.json"); e == nil {
			o, r = s.restore(t, name, i)
			fmt.Printf("resumed %s from %d\n", name, i)
			break
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
	if o == nil {
		if start > 0 {
			o, r = s.restore(t, pgName("Shared", s.seed), start)
			r.Name = name
		} else {
			f := 128
			if !shared {
				f = 320
			}
			o = newOptimizer(pgInit(s.c, s.seed, f))
			r = pgLog{Name: name, Order: s.order, Seed: s.seed, F: f}
			s.evaluate(&r, o, "initial")
		}
	}
	fmt.Printf("running %s from %d to %d at %s\n", name, o.step, end, time.Now().Format(time.RFC3339))
	for o.step < end {
		// Branch at the last step BEFORE deletion. Checkpoint boundaries
		// always contain the final state prior to the next intervention.
		if !shared && arm != "Small" && arm != "Target" {
			var ev pgChange
			switch n := o.step; n {
			case 2048, 5120, 8192:
				if arm == "PruneGrow" || arm == "Random" {
					drop := -1
					if arm == "Random" {
						var ok bool
						drop, ok = paired[n]
						if !ok {
							t.Fatal("missing matched sizes", n)
						}
					}
					o, ev = s.prune(o, (n-2048)/3072, drop)
				}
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
		}
		for range 4 {
			s.trainBlock(t, &r, o)
		}
		r.Step, r.F = o.step, o.m.f
		s.evaluate(&r, o, "trained")
		prefix := pgLogPath(name, o.step)
		mustWiki(o.state(prefix+".state", pgIdentity(name, r), false))
		mustWiki(saveJSON(prefix+".log.json", r))
	}
	if !shared {
		c := s.c
		if o.m.f != 320 {
			c.FFNWidth = o.m.f
		}
		if (arm == "Small" && o.m.f != 128) || (arm != "Small" && o.m.f != 320) {
			t.Fatal("final shape", arm, o.m.f)
		}
		qSave(t, pgRoot+name, o.m, c)
		r.WeightHash = pgHash(t, pgRoot+name+".safetensors")
		mustWiki(saveJSON(pgRoot+name+"-progress.json", r))
	}
	fmt.Println("complete", name, r.Step, o.m.count(), time.Now().Format(time.RFC3339))
	return r
}

func pgOrderHash(batches [][][]symbol) string {
	h := sha256.New()
	var buf [2]byte
	for _, batch := range batches {
		for _, col := range batch {
			for _, z := range col {
				le.PutUint16(buf[:], uint16(z[0]))
				h.Write(buf[:])
			}
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestPruneGrowTrain(t *testing.T) {
	key := os.Getenv("PG_TRAIN")
	if key == "" {
		t.Skip("PG_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	rows := pgRead(t, c, "train")
	s := pgStudy{c: c, g: loopDevice(t), cal: pgOrder(pgRead(t, c, "cal"), 0), dev: pgOrder(pgRead(t, c, "dev"), 0)}
	// Vary execution order across seeds, subject to PruneGrow preceding
	// Random, which needs the actually accepted widths for the same seed.
	sequences := map[int][]string{
		42:  {"PruneGrow", "Grow", "Target", "Random", "Small"},
		77:  {"Small", "Target", "PruneGrow", "Random", "Grow"},
		123: {"Grow", "PruneGrow", "Random", "Small", "Target"},
	}
	for _, k := range strings.Split(key, ",") {
		seed := qInt(k)
		if !slices.Contains(pgSeeds, seed) {
			t.Fatal("unknown seed")
		}
		s.seed = seed
		s.train = pgOrder(rows, seed)
		s.order = pgOrderHash(s.train)
		s.run(t, "Shared", nil)
		paired := map[int]int{}
		for _, arm := range sequences[seed] {
			r := s.run(t, arm, paired)
			if arm == "PruneGrow" {
				for _, ev := range r.Changes {
					if ev.Operation == "prune" {
						paired[ev.Step] = ev.Before - ev.After
					}
				}
				if len(paired) != 3 {
					t.Fatal("wrong count")
				}
			}
		}
	}
}
