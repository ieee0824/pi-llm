//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

const railRoot = "build/yamanote/"
const railModel = "build/long-ja/final/model"

func railLoad(t *testing.T) (*model, pixelCodec) {
	t.Helper()
	for ext, hash := range map[string]string{
		".json":        "2f0fed2471117f9a6ad2192cef1030593c0af52e6b0f3bde41d465087dde61c3",
		".safetensors": "8351482020130fead38201cabcd3470a970218a2dc344d7e0d12ae3d361b0458",
	} {
		b, e := os.ReadFile(railModel + ext)
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != hash {
			t.Fatalf("unexpected checkpoint %s %v", ext, e)
		}
	}
	m, c, e := loadPixel(railModel)
	if e != nil || c.Mode != "A" || len(c.ids) != 4096 {
		t.Fatal("Pixel A", e)
	}
	return m, c
}

func TestYamanoteMaterials(t *testing.T) {
	extra := os.Getenv("YAMANOTE") == "questions"
	if os.Getenv("YAMANOTE") != "make" && !extra {
		t.Skip("YAMANOTE=make")
	}
	t.Chdir("../..")
	_, c := railLoad(t)
	rows := railPairs()
	name := "pairs.jsonl"
	if extra {
		rows = railQuestions()
		name = "questions.jsonl"
	}
	seen := map[string]bool{}
	lookup := map[[17]rune]bool{}
	maxN := 0
	var out strings.Builder
	for _, r := range rows {
		b, e := json.Marshal(r)
		mustWiki(e)
		fmt.Fprintln(&out, string(b))
		for i, p := range r.Prompt {
			if r.Condition != "tail" && seen[p] {
				t.Fatal("duplicate", p)
			}
			seen[p] = true
			for _, end := range r.End {
				s := []rune(p + end)
				for _, v := range s {
					if _, ok := c.ids[v]; !ok {
						t.Fatalf("out of dictionary %c in %s", v, r.id())
					}
				}
				maxN = max(maxN, len(s))
				for j := 0; j+17 <= len(s); j++ {
					lookup[[17]rune(s[j:j+17])] = true
				}
			}
			if utf8.RuneCountInString(r.End[i]) != 5 {
				t.Fatal(r.End)
			}
		}
	}
	hits := map[[17]rune]int{}
	n, chars := 0, 0
	for _, set := range [][2]string{{originalRoot + "manifest.json", originalRoot + "books/"}, {moreRoot + "catalog.json", moreRoot}} {
		for _, b := range readLongManifest(set[0]) {
			if b.Split != "train" {
				continue
			}
			text := readLongText(set[1], b.ID)
			if set[1] != moreRoot {
				text = text[b.Start : b.Start+b.Used]
			}
			n++
			chars += len(text)
			for j := 0; j+17 <= len(text); j++ {
				k := [17]rune(text[j : j+17])
				if lookup[k] {
					hits[k]++
				}
			}
		}
	}
	for k, count := range hits {
		t.Log("overlap", string(k[:]), count)
	}
	if n != 457 || chars != 12578913 || len(hits) > 0 {
		t.Fatal(n, chars, len(hits))
	}
	t.Logf("pairs=%d unique prompts=%d max length=%d training=%d/%d overlap=0 corpus=%x", len(rows), len(seen), maxN, n, chars, sha256.Sum256([]byte(out.String())))
	mustWiki(os.MkdirAll(railRoot, 0755))
	mustWiki(os.WriteFile(railRoot+name, []byte(out.String()), 0644))
}

// Negative log probabilities sum over all five characters, including
// the common suffix whose likelihood can depend on the chosen answer.
func railMetal(t *testing.T, g *metalDevice, m *model, c pixelCodec, r railPair) railScore {
	var batch [][]symbol
	var ctx []int
	for _, prompt := range r.Prompt {
		for _, end := range r.End {
			batch = append(batch, c.encode(prompt+end))
			ctx = append(ctx, utf8.RuneCountInString(prompt))
		}
	}
	v, e := g.pixelContext(m, c, batch, ctx, false)
	if e != nil || v.n != 20 {
		t.Fatal("score", v, e)
	}
	// pixelPlan ends in lossGrad. Read its logits before sampling.
	op := g.forward[g.inferenceEnd-1]
	if int(op.args[0]) != g.labels || int(op.args[3]) != g.losses || int(op.args[5]) != c.widths[0] {
		t.Fatal("unexpected loss layout")
	}
	var res railScore
	for i := range batch {
		start := i*g.length + ctx[i] - 1
		side := i / 2
		for _, loss := range g.mem[g.losses+start : g.losses+start+5] {
			res.Bits[side][i%2] += float64(loss) / math.Ln2
		}
		off := int(op.args[1]) + start*c.widths[0]
		z := g.mem[off : off+c.widths[0]]
		a, b := batch[0][ctx[0]][0], batch[1][ctx[1]][0]
		odds := (float64(z[a]) - float64(z[b])) / math.Ln2
		if i%2 == 1 {
			if math.Abs(odds-res.Initial[side]) > 1e-5 {
				t.Fatal("future ending changed logits", r.id())
			}
			continue
		}
		res.Initial[side] = odds
		correct := []int{a, b}[side]
		best := z[correct]
		rank := 1
		for j := 256; j < len(z); j++ {
			if j == c.ids['」'] {
				continue
			}
			best = max(best, z[j])
			if z[j] > z[correct] || (z[j] == z[correct] && j < correct) {
				rank++
			}
		}
		res.Rank[side] = rank
		res.Kept[side] = rank <= 20 && math.Exp(float64(z[correct]-best)) >= 0.05
	}
	if r.Condition == "tail" && (res.Bits[0] != res.Bits[1] || res.Initial[0] != res.Initial[1]) {
		t.Fatal("tail control", r.id())
	}
	return res
}

func railCPU(m *model, c pixelCodec, text string, n int) (float64, []float32) {
	d := decoder(m, c)
	seq := c.encode(text)
	var bits float64
	var first []float32
	for i, x := range seq[:len(seq)-1] {
		h := d.push(x)
		if i < len(seq)-n-1 {
			continue
		}
		logits := (&tape{eval: true}).linear(m.emb, h).x
		if first == nil {
			first = logits
		}
		peak := slices.Max(logits)
		var total float64
		for _, z := range logits {
			total += math.Exp(float64(z - peak))
		}
		bits += (float64(peak-logits[seq[i+1][0]]) + math.Log(total)) / math.Ln2
	}
	return bits, first
}

func TestYamanoteScore(t *testing.T) {
	mode := os.Getenv("YAMANOTE")
	if mode != "verify" && mode != "score" && mode != "questions" {
		t.Skip("YAMANOTE=verify or score")
	}
	t.Chdir("../..")
	m, c := railLoad(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	rows := railPairs()
	input, output := "pairs.jsonl", "scores.csv"
	if mode == "questions" {
		rows = railQuestions()
		input, output = "questions.jsonl", "questions.csv"
	}
	var corpus strings.Builder
	for _, r := range rows {
		b, e := json.Marshal(r)
		mustWiki(e)
		fmt.Fprintln(&corpus, string(b))
	}
	raw, e := os.ReadFile(railRoot + input)
	mustWiki(e)
	if string(raw) != corpus.String() {
		t.Fatal("run materials check first")
	}
	// Group same lengths so the Metal graph can be reused.
	sort.SliceStable(rows, func(i, j int) bool { return len(rows[i].Prompt[0]) < len(rows[j].Prompt[0]) })
	var out strings.Builder
	fmt.Fprintln(&out, "id,bitsAA,bitsAB,bitsBA,bitsBB,firstA,firstB,rankA,rankB,keepA,keepB")
	n := 0
	var worst float64
	for _, r := range rows {
		if mode == "verify" && (r.Scene != 1 || r.Form != 1) {
			continue
		}
		s := railMetal(t, g, m, c, r)
		if mode == "verify" {
			for i, p := range r.Prompt {
				for j, end := range r.End {
					bits, z := railCPU(m, c, p+end, utf8.RuneCountInString(end))
					a := c.encode(r.End[0])[0][0]
					b := c.encode(r.End[1])[0][0]
					worst = max(worst, math.Abs(bits-s.Bits[i][j]), math.Abs(float64(z[a]-z[b])/math.Ln2-s.Initial[i]))
				}
			}
		}
		fmt.Fprintf(&out, "%s,%.9f,%.9f,%.9f,%.9f,%.9f,%.9f,%d,%d,%t,%t\n", r.id(), s.Bits[0][0], s.Bits[0][1], s.Bits[1][0], s.Bits[1][1], s.Initial[0], s.Initial[1], s.Rank[0], s.Rank[1], s.Kept[0], s.Kept[1])
		n++
		if n%250 == 0 {
			t.Log("scored", n)
		}
	}
	if mode == "verify" {
		t.Logf("%d pairs, maximum CPU/Metal difference %.9g bit", n, worst)
		if n != 32 || !(worst < 0.0005) {
			t.Fatal("parity")
		}
		return
	}
	mustWiki(os.WriteFile(railRoot+output, []byte(out.String()), 0644))
}

// Exploratory positive controls. Phrases are intentionally easy, not
// a random sample of Japanese or a matched estimate of an effect size.
func TestYamanoteLocal(t *testing.T) {
	if os.Getenv("YAMANOTE") != "local" {
		t.Skip("YAMANOTE=local")
	}
	t.Chdir("../..")
	m, c := railLoad(t)
	var out strings.Builder
	fmt.Fprintln(&out, "promptA,promptB,endA,endB,log2_A_over_B_given_A,log2_A_over_B_given_B")
	var all railTotals
	for _, q := range [][4]string{
		{"雨が", "風が", "降った。", "吹いた。"},
		{"目を", "耳を", "閉じる。", "すます。"},
		{"口を", "首を", "開いた。", "振った。"},
		{"涙を", "汗を", "流した。", "かいた。"},
		{"手紙を", "写真を", "書いた。", "撮った。"},
		{"顔を", "歯を", "洗った。", "磨いた。"},
		{"帯を", "帽子を", "しめた。", "被った。"},
		{"煙草を", "酒を", "吸った。", "飲んだ。"},
		{"本を", "歌を", "読んだ。", "歌った。"},
		{"犬が", "鳥が", "吠えた。", "飛んだ。"},
		{"馬に", "川を", "乗った。", "渡った。"},
		{"日が東から", "日が西に", "昇った。", "沈んだ。"},
		{"空は", "雪は", "青かった。", "白かった。"},
		{"火を", "水を", "つけた。", "飲んだ。"},
		{"腹が", "喉が", "減った。", "渇いた。"},
		{"米を", "魚を", "炊いた。", "釣った。"},
	} {
		var s railScore
		if len([]rune(q[2])) != len([]rune(q[3])) || q[2] == q[3] {
			t.Fatal(q)
		}
		for i := range 2 {
			for j := range 2 {
				text := q[i] + q[j+2]
				if len(c.encode(text)) != len([]rune(text)) {
					t.Fatal(text)
				}
				s.Bits[i][j], _ = railCPU(m, c, text, len([]rune(q[j+2])))
			}
		}
		all.add(s)
		fmt.Fprintf(&out, "%s,%s,%s,%s,%.7f,%.7f\n", q[0], q[1], q[2], q[3], s.Bits[0][1]-s.Bits[0][0], s.Bits[1][1]-s.Bits[1][0])
	}
	t.Log("points, both, opposite, direction", all.hits, all.both, all.opposite, all.up)
	mustWiki(os.WriteFile(railRoot+"local.csv", []byte(out.String()), 0644))
}
