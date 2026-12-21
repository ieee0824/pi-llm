//go:build darwin && cgo && metal

package train

import (
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func qReload(t *testing.T, key string) (*model, pixelCodec) {
	t.Helper()
	base, a := qOriginal(t)
	if key == "Base" {
		return base, a
	}
	name, step, found := strings.Cut(key, "@")
	if !found {
		step = "3200"
	}
	plan, _ := qKey(name)
	m, c, e := loadPixel(qRoot + name + "-" + step)
	if e != nil || c.Mode != "A" || c.Loop != "W2" || c.Alphabet != a.Alphabet || m.count() != 999492 {
		t.Fatal(key, e)
	}
	mode := qMode(plan)
	if mode != c.QueryLoRA || m.query != mode || (m.f == 322) != (plan == "FFN") {
		t.Fatal("wrong plan", key)
	}
	growthFrozen(t, base, m)
	if mode == querySecond || mode == queryValue {
		p := qData("dev")[0].prompt(1)
		ref, actual := qPass(base, a, p), qPass(m, c, p)
		if qDiff(ref[1], actual[1]) != 0 || !(qDiff(ref[2], actual[2]) > 0) {
			t.Fatal("not confined to second pass", key)
		}
	}
	return m, c
}
func qScores(t *testing.T, g *metalDevice, m *model, c pixelCodec, key, mode string, sets []string) {
	start := time.Now()
	var out strings.Builder
	w := csv.NewWriter(&out)
	mustWiki(w.Write([]string{"id", "row", "answer", "other", "argmax", "rank", "other_rank", "answer_bits", "margin_bits"}))
	for _, set := range sets {
		data := qData(set)
		count := 4
		if set == "gap64" {
			count = 1
		}
		var hits, anyName, four int
		var win, bits float64
		for b, groups := range slices.Collect(slices.Chunk(data, count)) {
			batch, ctx := qBatch(c, groups)
			met, e := g.pixelContext(m, c, batch, ctx, false)
			mustWiki(e)
			if met.n != 4*len(groups) {
				t.Fatal("targets")
			}
			hitcheck := 0
			for k, r := range groups {
				n := 0
				for j := range 4 {
					a, o := r.answer(j), r.answer(j^1)
					ix := k*4 + j
					row := ix*g.length + ctx[ix] - 1
					gold, alt := qSingle(c, a)[0], qSingle(c, o)[0]
					if int(g.mem[g.labels+row]) != gold {
						t.Fatal("target")
					}
					x := qLogits(g, row)
					top, rank, second := 0, 1, 1
					for h, v := range x {
						if !finite(float64(v)) {
							t.Fatal("bad score", r.id())
						}
						if v > x[top] {
							top = h
						}
						if v > x[gold] || v == x[gold] && h < gold {
							rank++
						}
						if v > x[alt] || v == x[alt] && h < alt {
							second++
						}
					}
					if b == 0 && k == 0 && j == 0 {
						// No answer token is used by this independent CPU decoder.
						d := decoder(m, c)
						var h vec
						for _, v := range c.encode(r.prompt(j)) {
							h = d.push(v)
						}
						y := (&tape{eval: true}).linear(m.emb, h)
						var err float64
						for i, z := range y.x {
							err = max(err, math.Abs(float64(z-x[i])))
						}
						if !(err < .001) {
							t.Fatal(key, set, "CPU/Metal", err)
						}
					}
					delta := float64(x[gold]-x[alt]) / math.Ln2
					loss := float64(g.mem[g.losses+row]) / math.Ln2
					bits += loss
					win += railWin(delta)
					if top == gold {
						hits++
						n++
						hitcheck++
					}
					if top == gold || top == alt {
						anyName++
					}
					mustWiki(w.Write([]string{r.id(), strconv.Itoa(j), a, o, qToken(c, top), strconv.Itoa(rank), strconv.Itoa(second), strconv.FormatFloat(loss, 'g', -1, 64), strconv.FormatFloat(delta, 'g', -1, 64)}))
				}
				if n == 4 {
					four++
				}
			}
			if hitcheck != met.hits {
				t.Fatal(key, set, met.hits, hitcheck)
			}
		}
		fmt.Printf("%s %s N=%d top=%d named=%d choice=%.1f all4=%d bits=%.5f t=%.1f\n", key, set, len(data)*4, hits, anyName, win, four, bits/float64(len(data)*4), time.Since(start).Seconds())
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(qRoot+key+"-"+mode+".csv", []byte(out.String()), 0644))
}

func TestQLoRADev(t *testing.T) {
	list := os.Getenv("QL_DEV")
	if list == "" {
		t.Skip("QL_DEV=Base,Second-42,...")
	}
	t.Chdir("../..")
	g := loopDevice(t)
	for _, key := range strings.Split(list, ",") {
		m, c := qReload(t, key)
		qScores(t, g, m, c, key, "dev", []string{"dev", "seen"})
	}
}

func TestQLoRAEval(t *testing.T) {
	list := os.Getenv("QL_EVAL")
	if list == "" {
		t.Skip("QL_EVAL=Base,Second-42,...")
	}
	t.Chdir("../..")
	g := loopDevice(t)
	_, c := qOriginal(t)
	samples := longUnseen(c, 513)
	if len(samples) != 95 {
		t.Fatal(len(samples))
	}
	for _, key := range strings.Split(list, ",") {
		if strings.Contains(key, "@") {
			t.Fatal("only final checkpoints")
		}
		m, c := qReload(t, key)
		fmt.Println("eval", key, time.Now().Format(time.RFC3339))
		qScores(t, g, m, c, key, "scores", []string{"seen", "dev", "main", "item", "phrase", "gap64"})
		rows, total := evalWindows(g, m, c, samples, 256, 64)
		var text strings.Builder
		fmt.Fprintln(&text, "arm,author,book,passage,quarter,bits,correct,tokens")
		for i, row := range rows {
			for j, x := range row {
				fmt.Fprintf(&text, "%s,%s,%s,%d,%d,%.9f,%d,%d\n", key, samples[i].group, samples[i].book, i, j+1, x.bits, x.hit, x.count)
			}
		}
		if key == "Base" {
			orig, e := os.ReadFile(loopArchive + "W2-42-language.csv")
			mustWiki(e)
			if strings.ReplaceAll(string(orig), "W2-42,", "Base,") != text.String() {
				t.Fatal("original language changed")
			}
		}
		mustWiki(os.WriteFile(qRoot+key+"-language.csv", []byte(text.String()), 0644))
		fmt.Println("language", key, total[3].bits/float64(total[3].count), total[3].hit, total[3].count)
	}
}
