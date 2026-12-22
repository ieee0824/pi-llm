//go:build darwin && cgo && metal

package train

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func namesTextData(t *testing.T, c pixelCodec) map[string][]namesExcerpt {
	t.Helper()
	want, e := os.ReadFile(namesTextArchive + "materials.sha256")
	mustWiki(e)
	orders, e := os.ReadFile(namesArchive + "continuation.sha256")
	mustWiki(e)
	if namesOrderHashes(namesPairs(), namesResumeSeedOffset) != string(orders) {
		t.Fatal("different question order")
	}
	for _, seed := range qSeeds {
		var b strings.Builder
		for _, v := range namesTextOrder(seed) {
			fmt.Fprintln(&b, v)
		}
		path := fmt.Sprintf("%sorder-%d.txt", namesTextRoot, seed)
		id, e := os.ReadFile(path)
		if e != nil || string(id) != b.String() || !strings.Contains(string(want), namesFileHash(path)) {
			t.Fatal("changed text order", seed, e)
		}
	}
	out := map[string][]namesExcerpt{}
	seen := map[namesSpan]string{}
	sources := map[string]string{}
	for _, kind := range []string{"Wiki", "Book"} {
		for _, part := range []string{"train", "test"} {
			key := kind + "-" + part
			path := namesTextRoot + key + ".jsonl"
			if !strings.Contains(string(want), namesFileHash(path)) {
				t.Fatal("changed material", key)
			}
			f, e := os.Open(path)
			mustWiki(e)
			scan := bufio.NewScanner(f)
			for scan.Scan() {
				var row namesExcerpt
				mustWiki(json.Unmarshal(scan.Bytes(), &row))
				id := kind + row.Source
				if prev := sources[id]; prev != "" && (kind == "Wiki" || prev != part) {
					t.Fatal("source repeated", key, id)
				}
				sources[id] = part
				if kind == "Wiki" && (qInt(row.Source)%20 == 0) != (part == "test") {
					t.Fatal("wrong page split")
				}
				if row.Offset < 0 || !namesProse(c, []rune(row.Text)) || len(c.encode(row.Text)) != wikiWindowRunes {
					t.Fatal("invalid window", key, row.Source)
				}
				for _, span := range namesSpans(row.Text) {
					if prev := seen[span]; prev != "" {
						t.Fatal("repeated span", key, id, prev)
					}
					seen[span] = id
				}
				out[key] = append(out[key], row)
			}
			mustWiki(scan.Err())
			mustWiki(f.Close())
			n := namesSteps
			if part == "test" {
				n = wikiTestSamples
			}
			if len(out[key]) != n {
				t.Fatal("sample count", key, len(out[key]), n)
			}
		}
	}
	t.Log("independent spans", len(seen), "source documents", len(sources))
	return out
}

func namesTextBatch(c pixelCodec, rows []namesExcerpt, order []int) ([][]symbol, []int, int) {
	b := make([][]symbol, len(order))
	ctx := make([]int, len(order))
	for j, idx := range order {
		b[j] = c.encode(rows[idx].Text)
		if len(b[j]) != wikiWindowRunes {
			panic("text batch is not one token per character")
		}
		ctx[j] = wikiPromptRunes
	}
	return b, ctx, len(order) * wikiTargetRunes
}

// Return step i (zero-based) of a 3:1 question/prose continuation.
// Consume exactly the first 9,216 question batches of the Long schedule.
func namesMixBatch(c pixelCodec, stream [][4]qGroup, rows []namesExcerpt, order []int, i int) ([][]symbol, []int, int) {
	if i%4 == 3 {
		return namesTextBatch(c, rows, order[i-3:i+1])
	}
	return namesBatch(c, stream[i-i/4][:])
}

func TestRailWikiCheck(t *testing.T) {
	if os.Getenv("RN_CHECK") != "wiki" {
		t.Skip("RN_CHECK=wiki")
	}
	t.Chdir("../..")
	base, c0 := qOriginal(t)
	corpus := namesTextData(t, c0)
	data := namesPairs()
	regular := loopDevice(t)
	compact := [2]*namesFrozen{{gpu: loopDevice(t)}, {gpu: loopDevice(t)}}
	a, c, ad := namesStart(t, base, 42, true)
	b, _, bd := namesStart(t, base, 42, true)
	ref, _, rd := namesStart(t, base, 42, true)
	left, right := newOptimizer(ad), newOptimizer(bd)
	stream, order := data.schedule(42+namesResumeSeedOffset), namesTextOrder(42)
	for i := range 8 {
		key := "Wiki-train"
		if i > 3 {
			key = "Book-train"
		}
		batch, ctx, n := namesMixBatch(c, stream, corpus[key], order, i)
		prose := i%4 == 3
		if n != 44 || prose != (len(batch) == 4) {
			t.Fatal("wrong allocation")
		}
		x, e := regular.pixelContext(a, c, batch, ctx, true)
		mustWiki(e)
		g := compact[qBool(prose)]
		y := g.train(b, c, batch, batch, ctx)
		loss, grad, weight := compareMetal(t, ad, bd, x, y)
		if loss != 0 || grad != 0 || weight != 0 || x.hits != y.hits || n != y.n {
			t.Fatal(i, loss, grad, weight, x.hits, y.hits)
		}
		if prose {
			for _, k := range rd.names {
				copy(rd.w[k].x, ad.w[k].x)
			}
			z := namesRefGrad(ref, c, batch, batch, ctx)
			le, ge, _ := compareMetal(t, rd, ad, z, x)
			t.Log(key, "labels", n, "error vs CPU", le, ge)
			for j, s := range batch {
				for pos := 0; pos < len(s)-1; pos++ {
					want := -1
					if pos+1 >= wikiPromptRunes {
						want = s[pos+1][0]
					}
					if int(regular.mem[regular.labels+j*regular.length+pos]) != want {
						t.Fatal("wrong text label", j, pos)
					}
				}
			}
		}
		mustWiki(left.update(n, i, namesRate(i+1, .4), true))
		mustWiki(right.update(n, i, namesRate(i+1, .4), true))
	}
	namesCheckModel(t, base, b, c)
}

func TestRailWikiTrain(t *testing.T) {
	list := os.Getenv("RN_MIX")
	if list == "" {
		t.Skip("RN_MIX=Wiki-42,Book-42,...")
	}
	t.Chdir("../..")
	base, c := qOriginal(t)
	corpus := namesTextData(t, c)
	data := namesPairs()
	want, e := os.ReadFile(namesArchive + "materials.sha256")
	if e != nil || string(want) != namesMaterial(t, data, c) {
		t.Fatal("changed questions", e)
	}
	for _, key := range strings.Split(list, ",") {
		plan, seed := qKey(key)
		if plan != "Book" && plan != "Wiki" {
			t.Fatal("unsupported mix", key)
		}
		t.Run(key, func(t *testing.T) {
			m, codec, delta := namesStart(t, base, seed, true)
			opt := newOptimizer(delta)
			devices := [2]*namesFrozen{{gpu: loopDevice(t)}, {gpu: loopDevice(t)}}
			stream, order := data.schedule(seed+namesResumeSeedOffset), namesTextOrder(seed)
			examples := corpus[plan+"-train"]
			var tr strings.Builder
			fmt.Fprintln(&tr, "arm,step,qa_labels,qa_bpc,qa_hits,prose_labels,prose_bpc,prose_hits,elapsed_s")
			var total [2]int
			var s [2]metrics
			start := time.Now()
			fmt.Println("start", key, start.Format(time.RFC3339), m.count(), delta.count())
			for i := range namesSteps {
				b, ctx, n := namesMixBatch(codec, stream, examples, order, i)
				kind := qBool(i%4 == 3)
				g := devices[kind]
				y := g.train(m, codec, b, b, ctx)
				if kind == 1 {
					clear(g.cache)
				} // A prose excerpt is never repeated.
				if n != 44 || y.n != n {
					t.Fatal("wrong target count", key, i, n, y.n)
				}
				total[kind] += n
				s[kind].n += n
				s[kind].hits += y.hits
				s[kind].loss += y.loss
				step := i + 1
				mustWiki(opt.update(n, i, namesRate(step, .4), true))
				if step%128 == 0 || step == 8 {
					line := fmt.Sprintf("%s,%d,%d,%.8f,%d,%d,%.8f,%d,%.2f", key, namesSteps+step, s[0].n, s[0].loss/math.Ln2/float64(s[0].n), s[0].hits, s[1].n, s[1].loss/math.Ln2/float64(s[1].n), s[1].hits, time.Since(start).Seconds())
					fmt.Println(line)
					fmt.Fprintln(&tr, line)
					mustWiki(os.WriteFile(namesTextRoot+key+"-train.csv", []byte(tr.String()), 0644))
					s = [2]metrics{}
				}
				if step%3072 == 0 {
					namesCheckModel(t, base, m, codec)
					qSave(t, fmt.Sprintf("%s%s-%d", namesRoot, key, namesSteps+step), m, codec)
				}
			}
			if total != [2]int{405504, 135168} || !slices.Equal(order, namesTextOrder(seed)) {
				t.Fatal("budget", total)
			}
			fmt.Println("complete", key, time.Now().Format(time.RFC3339), total, "reuse", devices[0].hits)
		})
	}
}
