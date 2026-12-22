//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// Never hand target IDs to the predictor. The incremental Go path has no
// training tape, no teacher token argument and no GPU graph state.
type pgPred struct {
	B  [pgLength]float64
	OK [pgLength]bool
}

func pgPredict(m *model, c pixelCodec, seq []symbol) pgPred {
	var p pgPred
	d := decoder(m, c)
	for j, z := range seq[:pgLength] {
		logits := namesLogits(d, z)
		best := namesTop(logits)
		correct := seq[j+1][0]
		p.B[j] = namesLoss(logits, correct)
		p.OK[j] = best == correct
	}
	return p
}
func pgParallel(n int, fn func(int)) {
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range 3 {
		wg.Go(func() {
			for j := range jobs {
				fn(j)
			}
		})
	}
	for j := range n {
		jobs <- j
	}
	close(jobs)
	wg.Wait()
}
func pgText(c pixelCodec, v []symbol) string {
	x := make([]rune, len(v))
	for i, z := range v {
		x[i] = c.letters[z[0]-256]
	}
	return string(x)
}
func pgChecked(t *testing.T, key string) (*model, pixelCodec, pgLog) {
	var l pgLog
	b, err := os.ReadFile(pgRoot + key + "-progress.json")
	mustWiki(err)
	mustWiki(json.Unmarshal(b, &l))
	m, c, e := loadPixel(pgRoot + key)
	mustWiki(e)
	if l.Step != pgSteps || l.Name != key || l.F != m.f || l.WeightHash != pgHash(t, pgRoot+key+".safetensors") ||
		c.Alphabet != pgCodec(t).Alphabet || m.query != queryValue || c.Loop != "W2" || m.count() != 538692+1440*m.f {
		t.Fatal("unexpected final", key)
	}
	return m, c, l
}

type pgParity struct {
	N, Classification, Large int
	Max, Absolute            float64
}
type pgResult struct {
	Name, ModelSHA string
	CPU, Metal     pgLoss
	Parity         pgParity
	Generation     [2][2][2]pgRepeat // source, selection rule, horizon
	Original       [2]pgRepeat
}

func pgScore(t *testing.T, g *metalDevice, m *model, c pixelCodec, r *pgResult, rows [2][][]symbol) {
	var out, flags strings.Builder
	fmt.Fprintln(&out, "source,index,targets,cpu_hits,metal_hits,cpu_bits,metal_bits,max_bit_delta,hit_differences,loss_flags")
	fmt.Fprintln(&flags, "source,index,position,cpu_hits,metal_hits,cpu_bits,metal_bits")
	for k, corpus := range rows {
		cpu := make([]pgPred, len(corpus))
		pgParallel(len(corpus), func(i int) { cpu[i] = pgPredict(m, c, corpus[i]) })
		offset := 0
		for block := range slices.Chunk(corpus, 8) {
			met, e := g.pixelBatch(m, c, block, false)
			mustWiki(e)
			if met.n != len(block)*pgLength {
				t.Fatal("missing labels")
			}
			for i := range block {
				var a, b pgRate
				var largest float64
				flips, large := 0, 0
				for j := range pgLength {
					pred := cpu[offset+i]
					n := i*pgLength + j
					x, y := pred.B[j], float64(g.mem[g.losses+n])/math.Ln2
					hit, ghit := qBool(pred.OK[j]), int(g.mem[g.hits+n])
					d := math.Abs(x - y)
					if !finite(d) {
						t.Fatal("invalid loss")
					}
					a.Bits += x
					b.Bits += y
					a.Hits += hit
					b.Hits += ghit
					a.N++
					b.N++
					largest = max(largest, d)
					flips += qBool(hit != ghit)
					large += qBool(d > .002)
					if hit != ghit || d > .002 {
						fmt.Fprintf(&flags, "%s,%d,%d,%d,%d,%.10f,%.10f\n", pgDocs[k], offset+i, j+1, hit, ghit, x, y)
					}
					r.Parity.Absolute += d
				}
				fmt.Fprintf(&out, "%s,%d,%d,%d,%d,%.10f,%.10f,%.9f,%d,%d\n", pgDocs[k], offset+i, a.N, a.Hits, b.Hits, a.Bits, b.Bits, largest, flips, large)
				r.Parity.Max = max(r.Parity.Max, largest)
				r.Parity.Classification += flips
				r.Parity.Large += large
				r.Parity.N += a.N
				for _, pair := range [][2]*pgRate{{&r.CPU[k], &a}, {&r.Metal[k], &b}} {
					dst, src := pair[0], pair[1]
					dst.Bits += src.Bits
					dst.Hits += src.Hits
					dst.N += src.N
				}
			}
			offset += len(block)
		}
	}
	mustWiki(os.WriteFile(pgRoot+r.Name+"-scores.csv", []byte(out.String()), 0644))
	mustWiki(os.WriteFile(pgRoot+r.Name+"-flags.csv", []byte(flags.String()), 0644))
	fmt.Printf("%s CPU %.6f Metal %.6f max loss delta %.7g, flags %d, hit differences %d/%d\n", r.Name, r.CPU.bpc(), r.Metal.bpc(), r.Parity.Max, r.Parity.Large, r.Parity.Classification, r.Parity.N)
}

var pgSelectors = []pixelSampling{
	{name: "greedy", temperature: 0, k: 1, penalty: 1},
	{name: "top20", temperature: 1, k: 20, penalty: 1},
}
var pgHorizons = []int{48, 128}

// These fixed, hand-written diagnostics are outside all test metrics.
var pgPrompts = []string{
	"雨の降る夜、私は",
	"小さな駅で二人は別れた。その翌朝、",
	"日本の鉄道は、全国",
	"この町の名前は、",
}

func pgSamplerCheck(t *testing.T) {
	t.Helper()
	var s sampleState
	s.start(19)
	p := []float32{0, -5}
	s.pick(p, pgSelectors[1], false)
	if p[1] <= 0 {
		t.Fatal("disable extra probability cutoffs for this comparison")
	}
}
func pgFree(t *testing.T, m *model, c pixelCodec, r *pgResult, rows [2][][]symbol, n int) {
	var out, raw strings.Builder
	fmt.Fprintln(&out, "source,index,policy,seed,length,period,extent,dup2,dup4,sha256")
	w := csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"source", "index", "policy", "seed", "prefix", "generated"}))
	for k, doc := range pgDocs {
		v := make([][2]string, n)
		seed := func(i int) uint32 { return uint32(1101 + 2000*k + i) }
		pgParallel(n, func(i int) {
			for j, s := range pgSelectors {
				v[i][j] = s.generate(m, c, pgText(c, rows[k][i][:16]), seed(i), 128)
			}
		})
		for i, pair := range v {
			prefix := pgText(c, rows[k][i][:16])
			write := func(mode, s string, sd uint32) {
				a := []rune(s)
				period, extent := pgPeriod(a)
				fmt.Fprintf(&out, "%s,%d,%s,%d,%d,%d,%d,%d,%d,%x\n", doc, i, mode, sd, len(a), period, extent, pgDuplicates(a, 2), pgDuplicates(a, 4), sha256.Sum256([]byte(s)))
			}
			truth := pgText(c, rows[k][i][16:64])
			r.Original[k].add([]rune(truth))
			write("original", truth, 0)
			for j, s := range pair {
				if utf8.RuneCountInString(s) != 128 || !utf8.ValidString(s) {
					t.Fatal("generation length", k, i)
				}
				for h, length := range pgHorizons {
					a := []rune(s)[:length]
					r.Generation[k][j][h].add(a)
					write(pgSelectors[j].name, string(a), seed(i))
				}
				mustWiki(w.Write([]string{doc, fmt.Sprint(i), pgSelectors[j].name, fmt.Sprint(seed(i)), prefix, s}))
			}
		}
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(pgRoot+r.Name+"-cycles.csv", []byte(out.String()), 0644))
	// Contains the prompts from the actual source articles. Keep local.
	mustWiki(os.WriteFile(pgRoot+r.Name+"-local.csv", []byte(raw.String()), 0644))
	raw.Reset()
	w = csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"model", "policy", "seed", "prompt", "output"}))
	for i, p := range pgPrompts {
		id := uint32(9001 + i)
		for _, sel := range pgSelectors {
			x := sel.generate(m, c, p, id, 128)
			mustWiki(w.Write([]string{r.Name, sel.name, fmt.Sprint(id), p, x}))
		}
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(pgRoot+r.Name+"-examples.csv", []byte(raw.String()), 0644))
	for j, p := range pgSelectors {
		fmt.Printf("%s %s suffixes 48: %d/%d, 128: %d/%d\n", r.Name, p.name,
			r.Generation[0][j][0].Cycles+r.Generation[1][j][0].Cycles, 2*n,
			r.Generation[0][j][1].Cycles+r.Generation[1][j][1].Cycles, 2*n)
	}
}

func TestPruneGrowFinal(t *testing.T) {
	wanted := os.Getenv("PG_FINAL")
	if wanted == "" {
		t.Skip("PG_FINAL=all or PruneGrow-42,Grow-42,...")
	}
	t.Chdir("../..")
	pgSamplerCheck(t)
	var allowed []string
	for _, s := range pgSeeds {
		for _, arm := range pgArms {
			allowed = append(allowed, pgName(arm, s))
		}
	}
	keys := strings.Split(wanted, ",")
	if wanted == "all" {
		keys = allowed
	}
	for _, key := range keys {
		if !slices.Contains(allowed, key) {
			t.Fatal(key)
		}
	}
	rows := pgRead(t, pgCodec(t), "test")
	g := loopDevice(t)
	for _, key := range keys {
		start := time.Now()
		m, c, l := pgChecked(t, key)
		path := pgRoot + key + "-final.json"
		if b, e := os.ReadFile(path); e == nil {
			var prev pgResult
			mustWiki(json.Unmarshal(b, &prev))
			if prev.Name != key || prev.ModelSHA != l.WeightHash || prev.Parity.N != 65536 {
				t.Fatal("bad existing result", key)
			}
			fmt.Println("already measured", key)
			continue
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
		fmt.Printf("testing %s at %s\n", key, time.Now().Format(time.RFC3339))
		r := pgResult{Name: key, ModelSHA: l.WeightHash}
		pgScore(t, g, m, c, &r, rows)
		pgFree(t, m, c, &r, rows, 128)
		mustWiki(saveJSON(path, r))
		fmt.Println("finished", key, time.Since(start).Round(time.Second))
	}
}

// Smoke check the evaluator on artificial text, not the study's holdouts.
func TestPruneGrowScoreCheck(t *testing.T) {
	if os.Getenv("PG_SCORE_CHECK") != "1" {
		t.Skip("PG_SCORE_CHECK=1")
	}
	t.Chdir("../..")
	pgSamplerCheck(t)
	c := pgCodec(t)
	m := pgInit(c, 316, 128)
	o := newOptimizer(m)
	g := loopDevice(t)
	var rows [2][][]symbol
	for j := range rows {
		for i := range 4 {
			a := (4*j + i) * pgLength
			rows[j] = append(rows[j], c.encode(string(c.letters[a:a+pgLength+1])))
		}
	}
	train := pgOrder(rows, 0)
	for range 3 {
		met, err := g.pixelBatch(m, c, train[0], true)
		mustWiki(err)
		mustWiki(o.update(met.n, o.step, .0002, true))
	}
	r := pgResult{Name: "artificial"}
	pgScore(t, g, m, c, &r, rows)
	if r.Parity.Max > .002 || r.Parity.Classification > 0 {
		t.Fatal(r.Parity)
	}
	a := pgMeasure(g, m, c, train)
	if math.Abs(a.bpc()-r.Metal.bpc()) > 1e-5 {
		t.Fatal("batch row alignment")
	}
	pgFree(t, m, c, &r, rows, 2)
	p := pgText(c, rows[0][1][:16])
	greedy := pgSelectors[0].generate(m, c, p, 1102, 16)
	d := decoder(m, c)
	var logits []float32
	for _, z := range c.encode(p) {
		logits = namesLogits(d, z)
	}
	for _, z := range c.encode(greedy) {
		if z[0] != 256+namesTop(logits[256:]) {
			t.Fatal("wrong greedy")
		}
		logits = namesLogits(d, z)
	}
	src := pgSelectors[1].generate(m, c, p, 1102, 128)
	if src != pgSelectors[1].generate(m, c, p, 1102, 128) {
		t.Fatal("non-deterministic sampling")
	}
}

func TestPruneGrowReserve(t *testing.T) {
	wanted := os.Getenv("PG_RESERVE")
	if wanted == "" {
		t.Skip("PG_RESERVE=all or a list of model names")
	}
	t.Chdir("../..")
	pgSamplerCheck(t)
	var allowed []string
	for _, s := range pgSeeds {
		for _, a := range pgAllArms() {
			allowed = append(allowed, pgName(a, s))
		}
	}
	keys := strings.Split(wanted, ",")
	if wanted == "all" {
		keys = allowed
	}
	rows := pgRead(t, pgCodec(t), "reserve")
	g := loopDevice(t)
	for _, key := range keys {
		if !slices.Contains(allowed, key) {
			t.Fatal("unknown model", key)
		}
		m, c, l := pgChecked(t, key)
		name := key + "-reserve"
		path := pgRoot + name + "-final.json"
		if b, e := os.ReadFile(path); e == nil {
			var prev pgResult
			mustWiki(json.Unmarshal(b, &prev))
			if prev.Name != name || prev.ModelSHA != l.WeightHash || prev.Parity.N != 32768 {
				t.Fatal("bad saved reserve result", name)
			}
			fmt.Println("already measured", name)
			continue
		} else if !os.IsNotExist(e) {
			t.Fatal(e)
		}
		start := time.Now()
		fmt.Println("testing", name, time.Now().Format(time.RFC3339))
		r := pgResult{Name: name, ModelSHA: l.WeightHash}
		pgScore(t, g, m, c, &r, rows)
		pgFree(t, m, c, &r, rows, 128)
		mustWiki(saveJSON(path, r))
		fmt.Println("finished", name, time.Since(start).Round(time.Second))
	}
}
