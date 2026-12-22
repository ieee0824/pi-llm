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
	"unicode/utf8"
)

const (
	qRoot    = "build/yamanote-lora/"
	qArchive = "experiments/2026-12-21-yamanote-lora/"
	qNames   = "健誠明勇博秀武俊浩茂淳剛聡翼薫透遥恵葵凛"
	qItems   = "本鍵傘箱花鈴袋紙"
	qGap     = "そのころのことをよく覚えている。しばらくの間、誰も何も言わない。しばらくして、私はまた口を開く。ひとまず話を元に戻すことにする。"
	qSteps   = 3200
)

var qSeeds = []int{42, 77, 123}

func qVerifyMaterial(t *testing.T, c pixelCodec) {
	mustWiki(os.MkdirAll(qRoot, 0755))
	var hashes strings.Builder
	for _, set := range []string{"train", "small", "dev", "main", "item", "phrase", "gap64", "seen"} {
		var b strings.Builder
		for _, r := range qData(set) {
			for i := range 4 {
				p, ans := r.prompt(i), r.answer(i)
				for _, v := range p + ans {
					if _, ok := c.ids[v]; c.ids != nil && !ok {
						t.Fatalf("%s unknown %q", set, v)
					}
				}
				j, e := json.Marshal([]string{r.id(), fmt.Sprint(i), p, ans})
				mustWiki(e)
				fmt.Fprintln(&b, string(j))
			}
		}
		raw := []byte(b.String())
		path := qRoot + set + ".jsonl"
		fmt.Fprintf(&hashes, "%x  %s\n", sha256.Sum256(raw), path)
		mustWiki(os.WriteFile(path, raw, 0644))
	}
	fmt.Print(hashes.String())
	mustWiki(os.WriteFile(qRoot+"materials.sha256", []byte(hashes.String()), 0644))
}

// Recreate the exact questions from the archive without a GPU or a model.
func TestQLoRAMaterial(t *testing.T) {
	t.Chdir("../..")
	qVerifyMaterial(t, pixelCodec{})
	got, e := os.ReadFile(qRoot + "materials.sha256")
	mustWiki(e)
	expected, e := os.ReadFile(qArchive + "materials.sha256")
	if e != nil || string(got) != string(expected) {
		t.Fatal("question set changed", e)
	}
}

type qPair [2]string

// A round robin has 19 rounds. Each person is involved exactly once
// per round. Do the split BEFORE generating either direction or cue.
func qRounds() [19][]qPair {
	names := strings.Split(qNames, "")
	rng := rand.New(rand.NewPCG(20261221, 1000000))
	rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	var out [19][]qPair
	for i := range out {
		for j := range 10 {
			out[i] = append(out[i], qPair{names[j], names[19-j]})
		}
		last := names[19]
		copy(names[2:], names[1:19])
		names[1] = last
	}
	return out
}

type qGroup struct {
	Set     string
	Names   qPair
	Item    string
	Reverse bool
}

func (r qGroup) id() string {
	return fmt.Sprintf("%s-%s%s-%s-%t", r.Set, r.Names[0], r.Names[1], r.Item, r.Reverse)
}

// Four rows in order: sender 0 / 1 crossed with sender / recipient query.
func (r qGroup) prompt(row int) string {
	x, y := r.Names[row/2], r.Names[1-row/2]
	clause := x + "が" + y + "に"
	if r.Reverse {
		clause = y + "に" + x + "が"
	}
	if slices.Contains(qPatternSets, r.Set) {
		return qPatternPrompt(r, clause, row)
	}
	if r.Set == "phrase" {
		return clause + r.Item + "を手渡した。" + r.Item + []string{"を手渡した人は", "を受け取った人は"}[row%2]
	}
	gap := ""
	if r.Set == "gap64" {
		gap = qGap
	}
	return clause + r.Item + "を渡した。" + gap + []string{"渡したのは", "受け取ったのは"}[row%2]
}
func (r qGroup) answer(row int) string { return r.Names[row/2^(row%2)] }

// Replaying the original one-letter experiment must never silently
// truncate a longer answer. Use namesBatch and namesPredict for those.
func qSingle(c pixelCodec, answer string) symbol {
	seq := c.encode(answer)
	if len(seq) != 1 || seq[0][0] < 256 || utf8.RuneCountInString(answer) != 1 {
		panic("single-letter LoRA benchmark requires one vocabulary character: " + answer)
	}
	return seq[0]
}

func qData(set string) []qGroup {
	all := qRounds()
	start, end, items := 0, 10, qItems
	switch set {
	case "train":
	case "small":
		end = 2
	case "dev":
		start, end, items = 10, 12, "本鍵"
	case "main":
		start, end, items = 12, 17, "本鍵"
	case "item":
		start, end, items = 12, 17, "笛"
	case "phrase", "gap64":
		start, end, items = 12, 17, "本"
	case "seen":
		// Use only the intersection across training arms, including Small.
		start, end, items = 0, 2, "本鍵"
	default:
		if !slices.Contains(qPatternSets, set) {
			panic("unknown set " + set)
		}
		start, end, items = 17, 19, "本鍵"
	}
	var groups []qGroup
	for _, round := range all[start:end] {
		for _, p := range round {
			for _, item := range items {
				for _, rev := range []bool{false, true} {
					groups = append(groups, qGroup{set, p, string(item), rev})
				}
			}
		}
	}
	return groups
}

func qSchedule(small bool, seed int) []qGroup {
	return qStream(small, seed, 1)
}

func qBatchGroups(plan string) int {
	if plan == "QVWide" {
		return 4
	}
	return 1
}

func qStream(small bool, seed, groups int) []qGroup {
	set := "train"
	if small {
		set = "small"
	}
	data := qData(set)
	rng := rand.New(rand.NewPCG(uint64(seed), 63324))
	var out []qGroup
	for len(out) < qSteps*groups {
		epoch := slices.Clone(data)
		rng.Shuffle(len(epoch), func(i, j int) { epoch[i], epoch[j] = epoch[j], epoch[i] })
		out = append(out, epoch...)
	}
	return out
}

func TestQLoRASplit(t *testing.T) {
	if utf8.RuneCountInString(qGap) != 64 || utf8.RuneCountInString(qNames) != 20 {
		t.Fatal("length")
	}
	pairs := map[string]bool{}
	held := map[string]bool{}
	for _, p := range fitExamples() {
		a, b := string([]rune(p.End[0])[0]), string([]rune(p.End[1])[0])
		held[a+b] = true
		held[b+a] = true
	}
	for i, round := range qRounds() {
		names := map[string]int{}
		for _, p := range round {
			if held[p[0]+p[1]] || pairs[p[0]+p[1]] || p[0] == p[1] {
				t.Fatal("overlap", i, p)
			}
			pairs[p[0]+p[1]] = true
			pairs[p[1]+p[0]] = true
			names[p[0]]++
			names[p[1]]++
		}
		for _, v := range qNames {
			if names[string(v)] != 1 {
				t.Fatal(i, v)
			}
		}
	}
	if len(pairs) != 380 {
		t.Fatal(len(pairs))
	}
	seen := map[string]bool{}
	for _, set := range []string{"train", "dev", "main", "item", "phrase", "gap64", "small", "seen"} {
		rows := qData(set)
		if n := map[string]int{"train": 1600, "small": 320, "dev": 80, "main": 200, "item": 100, "phrase": 100, "gap64": 100, "seen": 80}[set]; n != len(rows) {
			t.Fatal(set, n, len(rows))
		}
		for _, r := range rows {
			for j := range 4 {
				p := r.prompt(j)
				if (set == "small" || set == "seen") != seen[p] {
					t.Fatal(set, p)
				}
				seen[p] = true
				a, b := r.Names[j/2], r.Names[1-j/2]
				if strings.Count(p, a) != 1 || strings.Count(p, b) != 1 || !strings.Contains(p, a+"が") || !strings.Contains(p, b+"に") || (strings.Index(p, b) < strings.Index(p, a)) != r.Reverse {
					t.Fatal(p, a, b)
				}
				if j%2 == 0 && r.answer(j) != a || j%2 == 1 && r.answer(j) != b {
					t.Fatal(p, r.answer(j))
				}
				if j%2 == 0 && strings.Split(p, "。")[0] != strings.Split(r.prompt(j+1), "。")[0] {
					t.Fatal("question switch")
				}
			}
		}
	}
	for _, seed := range qSeeds {
		wide := qStream(false, seed, qBatchGroups("QVWide"))
		if len(wide) != 4*qSteps || !slices.Equal(wide[:qSteps], qSchedule(false, seed)) {
			t.Fatal("wide stream")
		}
		for epoch := range slices.Chunk(wide, 1600) {
			seen := map[string]bool{}
			for _, r := range epoch {
				seen[r.id()] = true
			}
			if len(seen) != 1600 {
				t.Fatal("wide epoch")
			}
		}
		for _, sm := range []bool{true, false} {
			freq := map[string]int{}
			schedule := qSchedule(sm, seed)
			for _, r := range schedule {
				freq[r.id()]++
			}
			if len(schedule) != qSteps || len(freq) != map[bool]int{true: 320, false: 1600}[sm] {
				t.Fatal("schedule")
			}
			for _, n := range freq {
				if n != qSteps/len(freq) {
					t.Fatal(n)
				}
			}
		}
	}
}

func qPass(m *model, c pixelCodec, text string) [][]vec {
	tr := &tape{eval: true}
	var x []vec
	for _, id := range c.encode(text) {
		x = append(x, c.input(m, tr, id))
	}
	out := [][]vec{x}
	for pass := range c.Loop.passes() {
		x = m.runCyclic(tr, x, 0, c.Loop, pass)
		out = append(out, x)
	}
	return out
}
func qDiff(a, b []vec) float64 {
	var d float64
	for i, h := range a {
		for j, x := range h.x {
			d = max(d, math.Abs(float64(x-b[i].x[j])))
		}
	}
	return d
}

func TestQLoRAMode(t *testing.T) {
	const s = "父が兄に本を渡した。渡したのは"
	c := codec("A", s)
	c.Loop = "W2"
	base := c.model(17, 16, 24)
	want := qPass(base, c, s)
	for _, mode := range []queryLoRA{querySecond, queryBoth, queryValue, queryValueBoth} {
		m := c.model(17, 16, 24)
		adapter := m.attachQuery(mode, 42)
		if m.count() != base.count()+adapter.count() || adapter.count() != 480 {
			t.Fatal("count")
		}
		if qDiff(want[2], qPass(m, c, s)[2]) != 0 {
			t.Fatal("zero init")
		}
		for _, pair := range append(slices.Clone(m.queryDelta[:]), m.valueDelta[:]...) {
			for i := range pair.b.x {
				pair.b.x[i] = .02 * float32((i%7)-2)
			}
		}
		out := qPass(m, c, s)
		if (qDiff(want[1], out[1]) == 0) != (mode == querySecond || mode == queryValue) || qDiff(want[2], out[2]) == 0 {
			t.Fatal("wrong pass", mode)
		}
		tr := &tape{eval: true}
		d := decoder(m, c)
		for i, z := range c.encode(s) {
			x := tr.norm(m.final, out[2][i])
			y := d.push(z)
			if !(qDiff([]vec{x}, []vec{y}) < 1e-5) {
				t.Fatal(mode, i)
			}
		}
	}
	for _, bad := range []string{`{"Mode":"A","QueryLoRA":"second"}`, `{"Mode":"A","Loop":"W2","QueryLoRA":"random"}`, `{"Mode":"A","Loop":"W2","FFNWidth":9000}`} {
		path := t.TempDir() + "/bad"
		if err := os.WriteFile(path+".json", []byte(bad), 0644); err != nil {
			t.Fatal(err)
		}
		if _, _, e := loadPixel(path); e == nil || !strings.Contains(e.Error(), "adaptation") {
			t.Fatal(e)
		}
	}
}
