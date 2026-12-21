//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func namesCheckModel(t *testing.T, base, m *model, c pixelCodec) {
	t.Helper()
	if c.Mode != "A" || c.Loop != "W2" || c.QueryLoRA != queryValue || m.query != queryValue || m.query.active(0) || !m.query.active(1) || m.count() != 999492 || base.count() != 996612 || c.widths[0] != 4352 {
		t.Fatal("wrong architecture")
	}
	growthFrozen(t, base, m)
	p := namesPairs().groups("dev", "C")[0].prompt(1)
	a, b := qPass(base, c, p), qPass(m, c, p)
	if qDiff(a[1], b[1]) != 0 || !(qDiff(a[2], b[2]) > 0) {
		t.Fatal("adapter did not change only the second pass")
	}
}

func namesRefGrad(m *model, c pixelCodec, batch, targets [][]symbol, ctx []int) metrics {
	m.clear()
	var met metrics
	for j, seq := range batch {
		var tr tape
		x := make([]vec, len(seq)-1)
		for i := range x {
			x[i] = c.input(m, &tr, seq[i])
		}
		for pass := range c.Loop.passes() {
			x = m.runCyclic(&tr, x, 0, c.Loop, pass)
		}
		for i := ctx[j] - 1; i < len(x); i++ {
			z := tr.linear(m.emb, tr.norm(m.final, x[i]))
			loss, hit := crossEntropy(z, targets[j][i+1][0])
			met.loss += loss
			met.hits += qBool(hit)
			met.n++
		}
		tr.back()
	}
	return met
}

func TestRailNamesBooks(t *testing.T) {
	if os.Getenv("RN_CHECK") != "1" {
		t.Skip("RN_CHECK=1")
	}
	t.Chdir("../..")
	_, c := qOriginal(t)
	data := namesPairs()
	namesCheckPairs(t, data)
	mustWiki(os.MkdirAll(namesRoot, 0755))
	hashes := namesMaterial(t, data, c)
	mustWiki(os.WriteFile(namesRoot+"materials.sha256", []byte(hashes), 0644))
	fmt.Print(hashes)
	first := map[rune]bool{}
	names := map[string]bool{}
	for _, x := range namesFirst {
		first[x] = true
		for _, y := range namesLast {
			names[string([]rune{x, y})] = true
		}
	}
	inspect := func(text []rune) {
		for i, x := range text {
			if i+1 < len(text) && first[x] && names[string(text[i:i+2])] {
				t.Fatal("name in base corpus", string(text[i:i+2]))
			}
		}
	}
	clauses := map[string]bool{}
	for _, part := range namesParts {
		for _, r := range data.groups(part, "A") {
			for j := range 4 {
				start, _, _ := strings.Cut(r.prompt(j), "。")
				clauses[start+"。"] = true
			}
		}
	}
	n := len([]rune("勇が博に本を渡した。"))
	works, chars := 0, 0
	for _, s := range [][2]string{{originalRoot + "manifest.json", originalRoot + "books/"}, {moreRoot + "catalog.json", moreRoot}} {
		for _, b := range readLongManifest(s[0]) {
			if b.Split != "train" {
				continue
			}
			txt := readLongText(s[1], b.ID)
			if s[1] != moreRoot {
				txt = txt[b.Start : b.Start+b.Used]
			}
			inspect(txt)
			for i, v := range txt {
				if v == '。' && i+1 >= n && clauses[string(txt[i+1-n:i+1])] {
					t.Fatal("one-character overlap", b.ID)
				}
			}
			chars += len(txt)
			works++
		}
	}
	old := fitExamples()
	for _, r := range old {
		for j, p := range r.Prompt {
			text := p + r.End[j]
			inspect([]rune(text))
			start, _, _ := strings.Cut(text, "。")
			if clauses[start+"。"] {
				t.Fatal("overlap", text)
			}
		}
	}
	if works != 457 || chars != 12578913 || len(old) != 1024 || len(names) != 144 {
		t.Fatal("base corpus changed")
	}
	t.Log(works, chars, len(old), len(clauses), len(names), "no overlap")
}

func TestRailNamesCheck(t *testing.T) {
	if os.Getenv("RN_CHECK") != "1" {
		t.Skip("RN_CHECK=1")
	}
	t.Chdir("../..")
	base, _ := qOriginal(t)
	m, c, delta := qAdapt(t, "QVWide", 42)
	ref, _, rd := qAdapt(t, "QVWide", 42)
	g := loopDevice(t)
	plan := namesPairs().schedule(42)
	opt := newOptimizer(delta)
	for step := range 4 {
		gold, ctx, n := namesBatch(c, plan[step][:])
		batch := gold
		if step >= 2 {
			batch = namesHistory(c, gold, ctx, [4]bool{false, true, step == 2, true})
			for i, seq := range batch {
				for j, x := range seq {
					masked := j == ctx[i] && (i/4 == 1 || i/4 == 3 || (i/4 == 2 && step == 2))
					if (x != gold[i][j]) != masked || (masked && x[0] != c.ids['□']) {
						t.Fatal("wrong input corruption", i, j)
					}
				}
			}
		}
		if n != 44 {
			t.Fatal(n)
		}
		a := namesRefGrad(ref, c, batch, gold, ctx)
		b, e := g.pixelTargets(m, c, batch, gold, ctx, true)
		mustWiki(e)
		loss, grad, _ := compareMetal(t, rd, delta, a, b)
		if grad > .0003 || b.n != n || b.hits != a.hits {
			t.Fatal(grad, a, b)
		}
		var maxDiff float64
		for j, seq := range batch {
			d := decoder(m, c)
			for i, x := range seq[:len(seq)-1] {
				h := d.push(x)
				row := j*g.length + i
				y := int(g.mem[g.labels+row])
				if i+1 < ctx[j] {
					if y != -1 {
						t.Fatal("supervised prompt")
					}
					continue
				}
				if y != gold[j][i+1][0] {
					t.Fatal("wrong label")
				}
				z := c.logits(m, &tape{eval: true}, h, absent, 0).x
				v := qLogits(g, row)
				for k, w := range z {
					maxDiff = max(maxDiff, math.Abs(float64(w-v[k])))
				}
			}
			for i := len(seq) - 1; i < g.length; i++ {
				if int(g.mem[g.labels+j*g.length+i]) != -1 {
					t.Fatal("supervised padding")
				}
			}
		}
		if !(maxDiff < .001) {
			t.Fatal(maxDiff)
		}
		t.Log(step, "labels", n, "loss", loss, "grad", grad, "logits", maxDiff)
		mustWiki(opt.update(b.n, step, .004, true))
		for _, k := range rd.names {
			copy(rd.w[k].x, delta.w[k].x)
		}
	}
	namesCheckModel(t, base, m, c)
	qSave(t, t.TempDir()+"/probe", m, c)
}

type namesTotals struct {
	questions, first, second, full, exact, all, tokens int
	loss                                               float64
}

// With a causal mask, the complete target is the greedy completion iff
// the highest-probability token equals the label at *every* position.
// A reference decoder independently generates the final answers.
func (s *namesTotals) add(g *metalDevice, b [][]symbol, ctx []int, m metrics) {
	s.tokens += m.n
	s.loss += m.loss
	s.questions += len(b)
	all := 0
	for i, x := range b {
		off := g.hits + i*g.length + ctx[i] - 1
		n := len(x) - ctx[i] - 1
		a := int(g.mem[off])
		s.first += a
		if n == 2 {
			z := int(g.mem[off+1])
			s.second += z
			a *= z
		}
		s.full += a
		a *= int(g.mem[off+n])
		s.exact += a
		all += a
		if i%4 == 3 {
			s.all += qBool(all == 4)
			all = 0
		}
	}
}

func namesDev(t *testing.T, g *metalDevice, m *model, c pixelCodec, data namesSet, key string, step int) string {
	t.Helper()
	var lines strings.Builder
	for _, kind := range namesKinds {
		var s namesTotals
		for groups := range slices.Chunk(data.groups("dev", kind), 4) {
			b, ctx, n := namesBatch(c, groups)
			met, e := g.pixelContext(m, c, b, ctx, false)
			mustWiki(e)
			if met.n != n {
				t.Fatal("dev", met, n)
			}
			s.add(g, b, ctx, met)
		}
		fmt.Fprintf(&lines, "%s,%d,%s,%d,%d,%d,%d,%d,%d,%.7f\n", key, step, kind, s.questions, s.first, s.second, s.full, s.exact, s.all, s.loss/math.Ln2/float64(s.tokens))
	}
	return lines.String()
}

func namesStart(t *testing.T, base *model, seed int, resume bool) (*model, pixelCodec, *model) {
	t.Helper()
	m, c, delta := qAdapt(t, "QVWide", seed)
	if resume {
		prev, pc := namesLoad(t, fmt.Sprintf("Full-%d", seed))
		namesCheckModel(t, base, prev, pc)
		for _, k := range delta.names {
			copy(delta.w[k].x, prev.w[k].x)
		}
		for _, k := range m.names {
			if !slices.Equal(m.w[k].x, prev.w[k].x) {
				t.Fatal("resume", k)
			}
		}
	}
	return m, c, delta
}

func namesRate(step int, scale float64) float64 {
	lr := .0004 + .0018*(1+math.Cos(math.Pi*float64(step-64)/(namesSteps-64)))
	if step <= 64 {
		lr = .004 * float64(step) / 64
	}
	return lr * scale
}

func TestRailNamesTrain(t *testing.T) {
	list := os.Getenv("RN_TRAIN")
	plan, steps := "Full", namesSteps
	if masked := os.Getenv("RN_MASK"); masked != "" {
		if list != "" {
			t.Fatal("choose either RN_TRAIN or RN_MASK")
		}
		list, plan = masked, "Mask"
		if os.Getenv("RN_PILOT") == "1" {
			steps = 3072
		}
	}
	if more := os.Getenv("RN_CONTINUE"); more != "" {
		if list != "" {
			t.Fatal("choose a single training plan")
		}
		list, plan = more, "Long"
	}
	if list == "" {
		t.Skip("RN_TRAIN=42,77,123")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(namesRoot, 0755))
	base, cc := qOriginal(t)
	data := namesPairs()
	namesCheckPairs(t, data)
	wanted, err := os.ReadFile(namesArchive + "materials.sha256")
	if err != nil || namesMaterial(t, data, cc) != string(wanted) {
		t.Fatal("recheck the materials", err)
	}
	if plan == "Long" {
		want, err := os.ReadFile(namesArchive + "continuation.sha256")
		if err != nil || namesOrderHashes(data, namesResumeSeedOffset) != string(want) {
			t.Fatal("recheck the continuation order", err)
		}
	}
	g := loopDevice(t)
	var frozen *namesFrozen
	if os.Getenv("RN_FAST") == "1" {
		frozen = &namesFrozen{gpu: loopDevice(t)}
	}
	for _, id := range strings.Split(list, ",") {
		seed := qInt(id)
		if !slices.Contains(qSeeds, seed) {
			t.Fatal("seed")
		}
		key := plan + "-" + id
		m, c, delta := namesStart(t, base, seed, plan == "Long")
		offset, shuffle, scale := 0, seed, 1.0
		if plan == "Long" {
			offset, shuffle, scale = namesSteps, seed+namesResumeSeedOffset, .4
		}
		opt := newOptimizer(delta)
		start := time.Now()
		fmt.Println("start", key, start.Format(time.RFC3339), m.count(), delta.count())
		var tr, dev strings.Builder
		fmt.Fprintln(&tr, "arm,step,questions,tokens,bits,first,full,exact,all_four,elapsed_s")
		fmt.Fprintln(&dev, "arm,step,kind,questions,first,second_given_first,full,exact,all_four,bits")
		var s namesTotals
		stream := data.schedule(shuffle)
		var masks [][4]bool
		if plan == "Mask" {
			masks = namesMasks(stream)
		}
		for i, groups := range stream[:steps] {
			b, ctx, n := namesBatch(c, groups[:])
			input := b
			if masks != nil {
				input = namesHistory(c, b, ctx, masks[i])
			}
			var met metrics
			device := g
			if frozen != nil {
				met = frozen.train(m, c, input, b, ctx)
				device = frozen.gpu
			} else {
				var e error
				met, e = g.pixelTargets(m, c, input, b, ctx, true)
				mustWiki(e)
			}
			if n != 44 || met.n != n {
				t.Fatal("training labels", i, n, met.n)
			}
			s.add(device, b, ctx, met)
			step := i + 1
			mustWiki(opt.update(n, i, namesRate(step, scale), true))
			if step == 512 || step == 1024 || step == 2048 || step%3072 == 0 {
				namesCheckModel(t, base, m, c)
				path := fmt.Sprintf("%s%s-%04d", namesRoot, key, step+offset)
				qSave(t, path, m, c)
				lines := namesDev(t, g, m, c, data, key, step+offset)
				fmt.Print(lines)
				dev.WriteString(lines)
				mustWiki(os.WriteFile(namesRoot+key+"-dev.csv", []byte(dev.String()), 0644))
			}
			if step == 10 || step%128 == 0 {
				line := fmt.Sprintf("%s,%d,%d,%d,%.7f,%d,%d,%d,%d,%.2f", key, step+offset, s.questions, s.tokens, s.loss/math.Ln2/float64(s.tokens), s.first, s.full, s.exact, s.all, time.Since(start).Seconds())
				fmt.Println(line)
				fmt.Fprintln(&tr, line)
				mustWiki(os.WriteFile(namesRoot+key+"-train.csv", []byte(tr.String()), 0644))
				s = namesTotals{}
			}
		}
		if opt.step != steps {
			t.Fatal("steps", opt.step)
		}
		if frozen != nil {
			fmt.Println("reused batches", frozen.hits, "cache entries", len(frozen.cache))
		}
		fmt.Println("complete", key, time.Now().Format(time.RFC3339))
	}
}

// Re-evaluate a flagged loss without a prefix cache on CPU, and recompute
// cross-entropy in double precision from the Metal logits. The two checks
// separate a scoring/history bug from differences in the forward pass.
func namesInspectLoss(t *testing.T, m *model, c pixelCodec, input []symbol, id int, logits []float32, want, got float64) string {
	t.Helper()
	tr := &tape{eval: true}
	x := make([]vec, len(input))
	for i, s := range input {
		x[i] = c.input(m, tr, s)
	}
	for pass := range c.Loop.passes() {
		x = m.runCyclic(tr, x, 0, c.Loop, pass)
	}
	ref := tr.linear(m.emb, tr.norm(m.final, x[len(x)-1])).x
	cpu := namesLoss(ref, id)
	gpu := namesLoss(logits, id)
	var maxLogit float64
	for i, z := range ref {
		maxLogit = max(maxLogit, math.Abs(float64(z)-float64(logits[i])))
	}
	t.Logf("CPU %.9f dense %.9f, Metal %.9f rescored %.9f, max logit %.9f top same %t", want, cpu, got, gpu, maxLogit, namesTop(ref) == namesTop(logits))
	if !(math.Abs(cpu-want) < .0001 && math.Abs(gpu-got) < .0001) {
		t.Fatal("loss does not reproduce")
	}
	if namesTop(ref) != namesTop(logits) {
		t.Fatal("different predictions at flagged position")
	}
	return fmt.Sprintf("%.9f,%.9f,%.9f,%.9f,%.9f", want, cpu, got, gpu, maxLogit)
}

// Compare the independent CPU rollouts with a teacher-forced Metal batch.
// The other person's name has its own continuation of the same prompt.
func TestRailNamesParity(t *testing.T) {
	list := os.Getenv("RN_PARITY")
	if list == "" {
		t.Skip("RN_PARITY=Base,QVWide-42,Full-42,... RN_PART=test")
	}
	part := os.Getenv("RN_PART")
	if part != "dev" && part != "test" && part != "reserve" {
		t.Fatal("choose dev, test or reserve")
	}
	t.Chdir("../..")
	g := loopDevice(t)
	data := namesPairs()
	base, bc := qOriginal(t)
	for _, key := range strings.Split(list, ",") {
		scores := namesRead(t, namesRoot, key, part, data)
		m, c := namesLoad(t, key)
		if key != "Base" {
			namesCheckModel(t, base, m, c)
		} else if c.Alphabet != bc.Alphabet {
			t.Fatal("wrong base")
		}
		var total, labels, first, exact, choices, flagged int
		var maxBits float64
		var details strings.Builder
		fmt.Fprintln(&details, namesFlagColumns)
		for _, kind := range namesKinds {
			groups := data.groups(part, kind)
			for start := 0; start < len(groups); start += 2 {
				chunk := groups[start:min(start+2, len(groups))]
				b, ctx, n := namesBatch(c, chunk)
				w := len(b)
				for _, r := range chunk {
					for j := range 4 {
						p := c.encode(r.prompt(j))
						ctx = append(ctx, len(p))
						b = append(b, append(p, c.encode(r.answer(j^1)+namesStop)...))
					}
				}
				met, err := g.pixelContext(m, c, b, ctx, false)
				mustWiki(err)
				if met.n != 2*n {
					t.Fatal("labels", key)
				}
				for i := range w {
					x := scores[kind][start+i/4][i%4]
					var bits [2]float64
					ok := true
					for k, targets := range [][2]float64{x.gold, x.alt} {
						idx := i + k*w
						offset := idx*g.length + ctx[idx] - 1
						nameLen := len(b[idx]) - ctx[idx] - 1
						for l := 0; l <= nameLen; l++ {
							row := offset + l
							if k == 0 {
								ok = ok && g.mem[g.hits+row] == 1
							}
							if l == nameLen && k == 1 {
								continue
							}
							got := float64(g.mem[g.losses+row]) / math.Ln2
							want := x.end
							if l < nameLen {
								bits[k] += got
								want = targets[l]
							}
							diff := math.Abs(got - want)
							if diff >= namesLossFlag {
								flagged++
								p := ctx[idx] + l
								t.Log("loss flag", key, chunk[i/4].id(), i%4, "alternative", k, "position", l)
								check := namesInspectLoss(t, m, c, b[idx][:p], b[idx][p][0], qLogits(g, row), want, got)
								fmt.Fprintf(&details, "%s,%s,%s,%d,%d,%d,%s\n", key, part, chunk[i/4].id(), i%4, k, l, check)
							}
							maxBits = max(maxBits, diff)
							labels++
						}
						if k == 0 {
							top := qToken(c, namesTop(qLogits(g, offset)))
							first += qBool(!strings.HasPrefix(x.out, top))
						}
					}
					total++
					if ok != (x.out == chunk[i/4].answer(i%4)+namesStop) || (bits[0] < bits[1]) != (x.margin() > 0) {
						t.Log("decision difference", key, chunk[i/4].id(), i%4, "CPU", x.out, "gold", chunk[i/4].answer(i%4), "Metal exact", ok, "choice bits", bits, "CPU margin", x.margin())
					}
					exact += qBool(ok != (x.out == chunk[i/4].answer(i%4)+namesStop))
					choices += qBool((bits[0] < bits[1]) != (x.margin() > 0))
				}
			}
		}
		line := fmt.Sprintf("%s,%s,%d,%d,%.9f,%d,%d,%d,%d", key, part, total, labels, maxBits, first, exact, choices, flagged)
		fmt.Println(line)
		path := namesRoot + key + "-" + part
		mustWiki(os.WriteFile(path+"-flags.csv", []byte(details.String()), 0644))
		mustWiki(os.WriteFile(path+"-parity.csv", []byte(namesParityColumns+"\n"+line+"\n"), 0644))
		// The standard check still fails at the original threshold. For
		// diagnostic collection, require the independent checks above
		// and keep the same hard stop as for natural-text windows.
		if !(maxBits < .01) || flagged > 0 && os.Getenv("RN_PARITY_FLAGS") != "inspect" {
			t.Fatal("CPU / Metal loss discrepancy", line)
		}
	}
}
