//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	stRoot    = "build/return-story/"
	stArchive = "experiments/2026-12-22-return-story/"
	stSteps   = 2048
	stObjects = "傘本箱鍵車筆服金"
	stNovel   = "机鏡皿船"
	stMid     = "二人は家へ帰った。"
	stLate    = "その後、二人は家に帰った。町は静かだった。しばらく平和な日が続いた。雨が降る日もあった。"
)

var stGaps = []string{"", "何日かたった。", "その日は雨だった。", "二人は同じ村にいた。"}
var stCues = [][2]string{{"返す日が来た。", "返す日を過ぎた。"}, {"返す日になった。", "もう返す日を過ぎていた。"}, {"今日は約束の日だ。", "期限は昨日までだった。"}}
var stKinds = []string{"K", "U", "O", "S", "T", "L"}

type stScene struct {
	Kind      string
	Names     qPair
	Item, Gap string
	Form, Cue int
}

func (h stScene) partners(k int) (string, string) {
	return h.Names[k/2], h.Names[1-k/2] // lender, borrower
}
func (h stScene) fact(k int) string {
	x, y := h.partners(k)
	switch h.Form {
	case 0:
		return x + "は" + y + "に" + h.Item + "を貸した。"
	case 1:
		return y + "は" + x + "から" + h.Item + "を借りた。"
	case 2:
		return x + "が" + y + "に" + h.Item + "を貸した。"
	case 3:
		return y + "が" + x + "から" + h.Item + "を借りた。"
	case 4:
		return y + "に" + h.Item + "を貸したのは" + x + "だ。"
	case 5:
		return x + "から" + h.Item + "を借りたのは" + y + "だ。"
	}
	panic("form")
}
func (h stScene) prompt(k int) string { return h.fact(k) + h.Gap + stCues[h.Cue][k%2] + "その時、" }
func (h stScene) order(k int) (string, string) {
	x, y := h.partners(k)
	if k%2 == 0 {
		return y, x
	}
	return x, y
}
func (h stScene) sentences(k int) (string, string) {
	a, b := h.order(k)
	if k%2 == 0 {
		return a + "は" + b + "に" + h.Item + "を返した。", b + "はそれを受け取った。"
	}
	return a + "は" + b + "に" + h.Item + "を返すように言った。", b + "はうなずいた。"
}
func (h stScene) answer(k int) string { x, y := h.sentences(k); return x + y }

// Build a fresh matching, disallowing even the unordered pairs used
// before. Only the last character of each participant changes K -> U.
func stPairs() []cxPair {
	excluded := map[qPair]bool{}
	source := namesPairs()
	for _, a := range source {
		for _, p := range a {
			excluded[namesKey(p)] = true
		}
	}
	for _, p := range cxPairs() {
		excluded[namesKey(p.U)], excluded[namesKey(p.K)] = true, true
	}
	known := map[string]bool{}
	for _, p := range source["trainB"] {
		known[p[0]], known[p[1]] = true, true
	}
	var unseen []string
	for i := range 12 {
		for j := 8; j < 12; j++ {
			unseen = append(unseen, namesGrid(i, j))
		}
	}
	rng := rand.New(rand.NewPCG(20261222, 12051))
	var out []cxPair
	rng.Shuffle(len(unseen), func(i, j int) { unseen[i], unseen[j] = unseen[j], unseen[i] })
	var search func([]string) bool
	search = func(rest []string) bool {
		if len(rest) == 0 {
			return true
		}
		a := []rune(rest[0])
		for j, person := range rest[1:] {
			b := []rune(person)
			if a[0] == b[0] || a[1] == b[1] {
				continue
			}
			k := qPair{string([]rune{a[0], b[1]}), string([]rune{b[0], a[1]})}
			u := qPair{rest[0], person}
			if !known[k[0]] || !known[k[1]] || excluded[namesKey(u)] || excluded[namesKey(k)] {
				continue
			}
			known[k[0]], known[k[1]] = false, false
			out = append(out, cxPair{k, u})
			if search(append(slices.Clip(rest[1:j+1]), rest[j+2:]...)) {
				return true
			}
			out = out[:len(out)-1]
			known[k[0]], known[k[1]] = true, true
		}
		return false
	}
	if !search(unseen) || len(out) != 24 {
		panic("name matching")
	}
	return out
}

func stTests() []stScene {
	pairs := stPairs()
	var rows []stScene
	for _, kind := range stKinds {
		for _, p := range pairs {
			for f := range 2 {
				for i := range 4 {
					h := stScene{kind, p.U, string([]rune(stObjects)[i]), stMid, f, 0}
					switch kind {
					case "K":
						h.Names = p.K
					case "O":
						h.Item = string([]rune(stNovel)[i])
					case "S":
						h.Form += 4
					case "T":
						h.Cue = 2
					case "L":
						h.Gap = stLate
					}
					rows = append(rows, h)
				}
			}
		}
	}
	return rows
}

func stOrder(seed int) []stScene {
	rng := rand.New(rand.NewPCG(20261222, uint64(990000+seed)))
	pool := namesPairs()["trainB"]
	seen := map[stScene]bool{}
	var out []stScene
	// Every 256 updates contains all two cue variants x four forms
	// x eight items x four gap lengths. Draw pairs in balanced rounds.
	var stream []qPair
	for len(stream) < stSteps {
		for _, j := range rng.Perm(len(pool)) {
			stream = append(stream, pool[j])
		}
	}
	for range stSteps / 256 {
		for _, j := range rng.Perm(256) {
			h := stScene{Kind: "train", Names: stream[len(out)], Item: string([]rune(stObjects)[j%8]), Form: j / 8 % 4, Cue: j / 32 % 2, Gap: stGaps[j/64]}
			if seen[h] {
				for _, i := range rng.Perm(len(pool)) {
					h.Names = pool[i]
					if !seen[h] {
						break
					}
				}
			}
			if seen[h] {
				panic("duplicate training story")
			}
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

func stBatches(pool [2][][]symbol, seed int) ([][][]symbol, [][][]symbol) {
	rng := rand.New(rand.NewPCG(2026122266, uint64(seed)))
	normal, starts := make([][][]symbol, stSteps), make([][][]symbol, stSteps/256)
	for _, docs := range pool {
		ix := rng.Perm(len(docs))
		for j, k := range ix[:stSteps*3] {
			normal[j/3] = append(normal[j/3], docs[k])
		}
		for j, k := range ix[stSteps*3 : stSteps*3+stSteps/2] {
			starts[j/128] = append(starts[j/128], docs[k][:16:16])
		}
	}
	return normal, starts
}

// Positions index the original facts, never previously written parts
// of the target. All other characters are ordinary cross entropy.
func (h stScene) positions(k int) map[int]int {
	fact := h.fact(k)
	first, _ := h.sentences(k)
	a, b := h.order(k)
	places := map[int]int{}
	add := func(w string, at int) {
		if strings.Count(fact, w) != 1 {
			panic("ambiguous fact")
		}
		start := utf8.RuneCountInString(fact[:strings.Index(fact, w)])
		for j := range utf8.RuneCountInString(w) {
			places[at+j] = start + j
		}
	}
	add(a, 0)
	add(b, utf8.RuneCountInString(a)+1)
	add(h.Item, utf8.RuneCountInString(a+b)+2)
	add(b, utf8.RuneCountInString(first))
	return places
}
func stTargets(c pixelCodec, h stScene, point bool) ([][]symbol, [][]symbol, []int) {
	rows, labels, ctx := make([][]symbol, 4), make([][]symbol, 4), make([]int, 4)
	for k := range 4 {
		prompt := c.encode(h.prompt(k))
		ctx[k] = len(prompt)
		rows[k] = append(prompt, c.encode(h.answer(k))...)
		labels[k] = slices.Clone(rows[k])
		for dst, src := range h.positions(k) {
			i := ctx[k] + dst
			id := rows[k][i][0]
			if id < 256 || id >= 4352 || src+1 > i-1 || id != rows[k][src][0] {
				panic("story position")
			}
			code := 1
			if point {
				code = 2 + src
			}
			labels[k][i][0] = code*apStride + id
		}
	}
	return rows, labels, ctx
}

func TestReturnStoryPlan(t *testing.T) {
	test := stTests()
	if len(test) != len(stKinds)*192 {
		t.Fatal("size")
	}
	used := map[qPair]bool{}
	for _, ps := range namesPairs() {
		for _, p := range ps {
			used[namesKey(p)] = true
		}
	}
	for _, p := range cxPairs() {
		used[namesKey(p.K)], used[namesKey(p.U)] = true, true
	}
	seen := map[string]bool{}
	for _, h := range stPairs() {
		for j := range 2 {
			k, u, v := []rune(h.K[j]), []rune(h.U[j]), []rune(h.U[1-j])
			if used[namesKey(h.K)] || used[namesKey(h.U)] || k[0] != u[0] || k[1] != v[1] || v[0] == u[0] || u[1] == v[1] || seen[h.K[j]] || seen[h.U[j]] {
				t.Fatal("fresh names", h)
			}
			seen[h.K[j]], seen[h.U[j]] = true, true
		}
	}
	held := map[string]bool{}
	for i, h := range test {
		if h.Kind != stKinds[i/192] {
			t.Fatal("test kind")
		}
		for k := range 4 {
			p := h.prompt(k)
			if held[p] || !strings.HasSuffix(p, "その時、") || h.answer(k) == h.answer(k^2) || len(h.positions(k)) != 7 {
				t.Fatal("counterfactual", i, k)
			}
			held[p] = true
			x, y := h.partners(k)
			if k%2 == 0 && h.answer(k) != y+"は"+x+"に"+h.Item+"を返した。"+x+"はそれを受け取った。" {
				t.Fatal("return")
			}
			if k%2 == 1 && h.answer(k) != x+"は"+y+"に"+h.Item+"を返すように言った。"+y+"はうなずいた。" {
				t.Fatal("late")
			}
		}
	}
	for _, seed := range pgSeeds {
		train := stOrder(seed)
		names := map[string]bool{}
		if len(train) != stSteps {
			t.Fatal("training")
		}
		for _, h := range train {
			names[h.Names[0]] = true
			names[h.Names[1]] = true
			for k := range 4 {
				if held[h.prompt(k)] {
					t.Fatal("overlap")
				}
			}
		}
		if len(names) != 96 {
			t.Fatal("training names")
		}
		for _, p := range stPairs() {
			for j := range 2 {
				if !names[p.K[j]] || names[p.U[j]] {
					t.Fatal("name split")
				}
			}
		}
	}
	sibling := stScene{"sisters", qPair{"姉", "妹"}, "傘", "", 0, 0}
	if sibling.answer(0) != "妹は姉に傘を返した。姉はそれを受け取った。" || sibling.answer(1) != "姉は妹に傘を返すように言った。妹はうなずいた。" {
		t.Fatal("control")
	}
}

func stAudit(t *testing.T, c pixelCodec) ([]byte, []byte) {
	var pairs, orders strings.Builder
	fmt.Fprintln(&pairs, "pair,K0,K1,U0,U1")
	for i, p := range stPairs() {
		fmt.Fprintf(&pairs, "%d,%s,%s,%s,%s\n", i, p.K[0], p.K[1], p.U[0], p.U[1])
	}
	fmt.Fprintln(&orders, "split,seed,scenes,teacher_chars,pointer_chars,min_sequence,max_sequence,scene_sha256")
	check := func(split string, seed int, scenes []stScene) {
		total, targets, short, long := 0, 0, 1000, 0
		for _, h := range scenes {
			rows, labels, ctx := stTargets(c, h, true)
			for k, v := range rows {
				if pgText(c, v) != h.prompt(k)+h.answer(k) || len(v)-ctx[k] > 32 || (len(v) > 65) != (h.Kind == "L") || utf8.RuneCountInString(h.prompt(k)) != ctx[k] {
					t.Fatal("length", len(v), h, k)
				}
				if len(v) > long {
					long = len(v)
				}
				if len(v) < short {
					short = len(v)
				}
				total += len(v) - ctx[k]
				count := 0
				for i, y := range labels[k] {
					z := y[0] / apStride
					if z < 2 {
						continue
					}
					pos := z - 2
					if i < ctx[k] || pos >= utf8.RuneCountInString(h.fact(k)) || v[pos][0] != v[i][0] || y[0]%apStride != v[i][0] {
						t.Fatal("pointer", k, i)
					}
					count++
				}
				if count != 7 {
					t.Fatal("training positions")
				}
				targets += count
			}
		}
		fmt.Fprintf(&orders, "%s,%d,%d,%d,%d,%d,%d,%s\n", split, seed, len(scenes), total, targets, short, long, crHash(scenes))
	}
	tests := stTests()
	for j, key := range stKinds {
		check(key, 0, tests[j*192:j*192+192])
	}
	for _, seed := range pgSeeds {
		check("train", seed, stOrder(seed))
	}
	return []byte(pairs.String()), []byte(orders.String())
}

func stBank(t *testing.T) *mpBank {
	b := cxBank(t)
	cxInputs(t)
	n := 0
	rnRead(cxRoot+"natural.jsonl", func(v namesExcerpt) {
		b.seen.add(v.Text, true)
		if n < 128 {
			b.oldWiki[v.Source] = true
		} else {
			b.previousBook[b.byID[v.Source]] = true
		}
		n++
	})
	if n != 256 {
		t.Fatal("prior normal")
	}
	return b
}
func TestReturnStoryData(t *testing.T) {
	if os.Getenv("ST_DATA") != "1" {
		t.Skip("ST_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(stRoot, 0755))
	c := pgCodec(t)
	pairs, orders := stAudit(t, c)
	b := stBank(t)
	articles, books, writers := mpEligible(t, b, c)
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	var audit, files strings.Builder
	fmt.Fprintln(&audit, "source,index,id,offset,window_sha256")
	old := 0
	for _, author := range writers[:4] {
		old += qBool(b.previousBook[author])
	}
	docs := [2]map[string]bool{{}, {}}
	for j, d := range pgDocs {
		for i := range 128 {
			w := writers[i%4]
			for {
				var v namesExcerpt
				if j == 0 {
					if len(articles) == 0 {
						t.Fatal("empty wiki")
					}
					v, articles = articles[0], articles[1:]
					if b.oldWiki[v.Source] {
						t.Fatal("article")
					}
				} else {
					if len(books[w]) == 0 {
						t.Fatal("writer")
					}
					v, books[w] = books[w][0], books[w][1:]
					if b.authors[w] || b.byID[v.Source] != w {
						t.Fatal("author")
					}
				}
				if b.seen.add(v.Text, false) {
					continue
				}
				seq := c.encode(v.Text)
				if len(seq) != 65 || slices.ContainsFunc(seq, func(x symbol) bool { return x[0] < 256 }) || pgText(c, seq) != v.Text {
					t.Fatal("text")
				}
				if j == 0 {
					b.oldWiki[v.Source] = true
				}
				docs[j][v.Source] = true
				b.seen.add(v.Text, true)
				mustWiki(enc.Encode(v))
				fmt.Fprintf(&audit, "%s,%d,%s,%d,%s\n", d, i, v.Source, v.Offset, ulDigest(v.Text))
				break
			}
		}
	}
	if len(docs[0]) != 128 {
		t.Fatal("duplicate wiki")
	}
	write := func(p string, v []byte) {
		if x, e := os.ReadFile(stRoot + p); e == nil && !bytes.Equal(x, v) {
			t.Fatal("changed", p)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(stRoot+p, v, 0600))
		fmt.Fprintf(&files, "%x  %s%s\n", sha256.Sum256(v), stRoot, p)
	}
	write("natural.jsonl", data.Bytes())
	write("names.csv", pairs)
	write("orders.csv", orders)
	write("sources.csv", []byte(audit.String()))
	manifest := []byte(files.String())
	write("data.sha256", manifest)
	fmt.Printf("wiki=%d book=%d authors=4 shared_authors=%d inputs=256\n%s", len(docs[0]), len(docs[1]), old, files.String())
}

const stManifest = "3462b43531bfa863abd05fa5e9c709cdcbb2666cab35ed21d5c8f1deaf0d1aac"

func stInputs(t *testing.T) {
	if pgHash(t, stRoot+"data.sha256") != stManifest {
		t.Fatal("story input changed")
	}
	input, e := os.ReadFile(stRoot + "data.sha256")
	mustWiki(e)
	for _, p := range []string{"orders.csv", "names.csv", "natural.jsonl", "sources.csv"} {
		if !strings.Contains(string(input), pgHash(t, stRoot+p)+"  "+stRoot+p+"\n") {
			t.Fatal(p)
		}
	}
	orders, e := os.ReadFile(stRoot + "orders.csv")
	mustWiki(e)
	tests := stTests()
	for j := range stKinds {
		if !bytes.Contains(orders, []byte(crHash(tests[j*192:j*192+192]))) {
			t.Fatal("test changed", j)
		}
	}
	for _, s := range pgSeeds {
		if !bytes.Contains(orders, []byte(crHash(stOrder(s)))) {
			t.Fatal("training changed", s)
		}
	}
}
