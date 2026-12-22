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
)

const (
	cxRoot    = "build/recombination/"
	cxArchive = "experiments/2026-12-22-recombination/"
	cxGap     = "それは、ずっと昔の出来事だ。"
)

var cxStyles = []string{"00", "01", "10", "11", "22"}

// Neither part of the final register appears in role training. X is
// always the answer to question 0, independent of order of mention.
var cxNovel = []struct{ fact, ask [2]string }{
	{[2]string{"Xの持っていたZがYの物になった。", "YはXの持ち物だったZをもらった。"}, [2]string{"元のZの持ち主は", "今のZの持ち主は"}},
	{[2]string{"XはZを去った。Yは動かなかった。", "YはZにとどまった。Xは去った。"}, [2]string{"Zから去った人は", "そのままZにいた人は"}},
	{[2]string{"XがZ。その後にYがZ。", "YがZ。その前にXはすでにZ。"}, [2]string{"最初にZのは", "最後にZのは"}},
	{[2]string{"Xの発言のためにZ。Yは関係がない。", "Yは関係なく、Xの発言のためにZ。"}, [2]string{"Zもとになる発言をしたのは", "Zのと関係がないのは"}},
}

func cxWord(d, i int, style string) (string, [2]string) {
	h := crTemplates[d]
	fact, ask := h.facts, h.query
	switch style {
	case "00", "01", "10", "11":
		if style[0] == '1' {
			fact = h.other
		}
		if style[1] == '1' {
			ask = h.extra
		}
	case "22":
		fact, ask = cxNovel[d].fact, cxNovel[d].ask
	default:
		panic("unknown formulation")
	}
	words := strings.Fields(h.things)
	sub := func(s string) string { return strings.ReplaceAll(s, "Z", words[(i/2+d)%len(words)]) }
	return sub(fact[i%2]), [2]string{sub(ask[0]), sub(ask[1])}
}

// Preserve the exact per-seed order of identities, roles, topics, objects
// and gaps. Only the forms used for a fact and a question can change.
func cxOrder(seed int) []crGroup {
	base := crMaterial("train")
	index := make(map[crGroup]int)
	for j, h := range base {
		if _, ok := index[h]; ok {
			panic("duplicate scene")
		}
		index[h] = j
	}
	order := apOrder(seed)
	for n, h := range order {
		j, ok := index[h]
		i, d := j%64, j/64%4
		f, q := cxWord(d, i, "00")
		if !ok || f != h.Fact || q != h.Ask || h.Topic != crTemplates[d].topic {
			panic("not paired")
		}
		style := [4]string{"00", "00", "01", "10"}[(i/2+d+n/len(base))%4]
		order[n].Fact, order[n].Ask = cxWord(d, i, style)
	}
	return order
}

type cxPair struct{ K, U qPair }

func cxPairs() []cxPair {
	blocked := map[qPair]bool{}
	for _, split := range namesPairs() {
		for _, p := range split {
			blocked[namesKey(p)] = true
		}
	}
	familiar := map[string]bool{}
	for _, g := range crMaterial("train") {
		for _, s := range g.Names {
			familiar[s] = true
		}
	}
	// Form a perfect matching on the 48 held-out names. The last
	// characters of each pair must also yield two familiar distinct names.
	var names []string
	for i := range 12 {
		for z := 8; z < 12; z++ {
			names = append(names, namesGrid(i, z))
		}
	}
	rng := rand.New(rand.NewPCG(2026122227, 101))
	rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	var choices [48][]cxPair
	for i, a := range names {
		for _, b := range names {
			x, y := []rune(a), []rune(b)
			u, k := qPair{a, b}, qPair{string([]rune{x[0], y[1]}), string([]rune{y[0], x[1]})}
			if x[0] == y[0] || x[1] == y[1] || blocked[namesKey(u)] || blocked[namesKey(k)] ||
				familiar[a] || familiar[b] || !familiar[k[0]] || !familiar[k[1]] {
				continue
			}
			choices[i] = append(choices[i], cxPair{k, u})
		}
	}
	used := map[string]bool{}
	available := func(p cxPair) bool { return !used[p.U[0]] && !used[p.U[1]] && !used[p.K[0]] && !used[p.K[1]] }
	var result []cxPair
	var search func() bool
	search = func() bool {
		if len(result) == 24 {
			return true
		}
		next, least := -1, 49
		for i, s := range names {
			if used[s] {
				continue
			}
			count := 0
			for _, p := range choices[i] {
				count += qBool(available(p))
			}
			if count == 0 {
				return false
			}
			if count < least {
				next, least = i, count
			}
		}
		for _, p := range choices[next] {
			if !available(p) {
				continue
			}
			used[p.K[0]], used[p.K[1]], used[p.U[0]], used[p.U[1]] = true, true, true, true
			result = append(result, p)
			if search() {
				return true
			}
			used[p.K[0]], used[p.K[1]], used[p.U[0]], used[p.U[1]] = false, false, false, false
			result = result[:len(result)-1]
		}
		return false
	}
	if !search() {
		panic("no matching of 24 pairs")
	}
	rng.Shuffle(len(result), func(i, j int) { result[i], result[j] = result[j], result[i] })
	return result
}

func cxGroups() []crGroup {
	pairs := cxPairs()
	var out []crGroup
	for _, kind := range []string{"K", "U"} {
		for _, style := range cxStyles {
			for d, h := range crTemplates {
				for i, p := range pairs {
					names := p.K
					if kind == "U" {
						names = p.U
					}
					f, q := cxWord(d, i, style)
					out = append(out, crGroup{kind + style, h.topic, names, f, cxGap, q})
				}
			}
		}
	}
	return out
}

func TestRecombinationPlan(t *testing.T) {
	seen, old, known := map[string]bool{}, map[qPair]bool{}, map[string]bool{}
	for _, v := range namesPairs() {
		for _, p := range v {
			old[namesKey(p)] = true
		}
	}
	for _, g := range crMaterial("train") {
		for _, s := range g.Names {
			known[s] = true
		}
	}
	for _, p := range cxPairs() {
		for j := range 2 {
			a, b, c := []rune(p.K[j]), []rune(p.U[j]), []rune(p.U[1-j])
			if !known[string(a)] || known[string(b)] || old[namesKey(p.K)] || old[namesKey(p.U)] || seen[string(a)] || seen[string(b)] || a[0] != b[0] || a[1] != c[1] || a[0] == c[0] || a[1] == b[1] {
				t.Fatal(p)
			}
			seen[string(a)], seen[string(b)] = true, true
		}
	}
	if len(seen) != 96 || len(cxGroups()) != 960 {
		t.Fatal("count")
	}
	for _, seed := range pgSeeds {
		changed := cxOrder(seed)
		exact := make(map[crGroup][4]int)
		for i, x := range apOrder(seed) {
			y := changed[i]
			if x.Names != y.Names || x.Topic != y.Topic || x.Gap != y.Gap || x.Kind != y.Kind {
				t.Fatal(i)
			}
			a := exact[x]
			a[2*qBool(x.Fact != y.Fact)+qBool(x.Ask != y.Ask)]++
			exact[x] = a
		}
		if len(exact) != 1024 {
			t.Fatal("train groups")
		}
		for _, a := range exact {
			if a != [4]int{2, 1, 1, 0} {
				t.Fatal(a)
			}
		}
	}
}

func cxAudit(t *testing.T, c pixelCodec) ([]byte, []byte) {
	var pairs, orders strings.Builder
	fmt.Fprintln(&pairs, "index,K0,K1,U0,U1")
	for j, p := range cxPairs() {
		fmt.Fprintf(&pairs, "%d,%s,%s,%s,%s\n", j, p.K[0], p.K[1], p.U[0], p.U[1])
	}
	fmt.Fprintln(&orders, "set,seed,scenes,max_sequence,characters,scene_sha256")
	check := func(set string, seed int, rows []crGroup, want int) {
		seen := map[string]bool{}
		longest := 0
		for _, g := range rows {
			for k := range 4 {
				s := g.prompt(k) + g.answer(k) + namesStop
				seq := c.encode(s)
				if len(seq) > 65 || slices.ContainsFunc(seq, func(z symbol) bool { return z[0] < 256 }) || pgText(c, seq) != s {
					t.Fatalf("length=%d unsupported in %s %v", len(seq), s, strings.Map(func(r rune) rune {
						if c.ids[r] < 256 {
							return r
						}
						return -1
					}, s))
				}
				if set == "test" && seen[s] {
					t.Fatal("duplicate test", s)
				}
				seen[s] = true
				longest = max(longest, len(seq))
			}
		}
		if n := apPositionAudit(t, c, rows); n != want {
			t.Fatal(n)
		}
		fmt.Fprintf(&orders, "%s,%d,%d,%d,%d,%s\n", set, seed, len(rows), longest, want, crHash(rows))
	}
	check("test", 0, cxGroups(), 7680)
	for _, seed := range pgSeeds {
		check("train", seed, cxOrder(seed), 28672)
	}
	return []byte(pairs.String()), []byte(orders.String())
}

func cxBank(t *testing.T) *mpBank {
	b := lrBank(t)
	if pgHash(t, lrRoot+"openings.jsonl") != lrInput || pgHash(t, soRoot+"data.sha256") != soManifest {
		t.Fatal("prior manifests")
	}
	v, e := os.ReadFile(soRoot + "data.sha256")
	mustWiki(e)
	if !strings.Contains(string(v), pgHash(t, soRoot+"prompts.jsonl")+"  "+soRoot+"prompts.jsonl\n") {
		t.Fatal("prior probes")
	}
	for j, path := range []string{lrRoot + "openings.jsonl", soRoot + "prompts.jsonl"} {
		n := 0
		rnRead(path, func(w namesExcerpt) {
			b.seen.add(w.Text, true)
			if n < 128>>j {
				b.oldWiki[w.Source] = true
			} else {
				b.previousBook[b.byID[w.Source]] = true
			}
			n++
		})
		if n != 256>>j {
			t.Fatal("prior count")
		}
	}
	return b
}

func TestRecombinationData(t *testing.T) {
	if os.Getenv("CX_DATA") != "1" {
		t.Skip("CX_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(cxRoot, 0755))
	c := pgCodec(t)
	pairs, orders := cxAudit(t, c)
	b := cxBank(t)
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
		if x, e := os.ReadFile(cxRoot + p); e == nil && !bytes.Equal(x, v) {
			t.Fatal("changed", p)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(cxRoot+p, v, 0600))
		fmt.Fprintf(&files, "%x  %s%s\n", sha256.Sum256(v), cxRoot, p)
	}
	write("natural.jsonl", data.Bytes())
	write("names.csv", pairs)
	write("orders.csv", orders)
	write("sources.csv", []byte(audit.String()))
	manifest := []byte(files.String())
	write("data.sha256", manifest)
	fmt.Printf("wiki=%d book=%d authors=4 shared_authors=%d inputs=256\n%s", len(docs[0]), len(docs[1]), old, files.String())
}

const cxManifest = "73139ceaae186db8be34ad4075555da073dedc92a6dd6a63509762835e254d39"

func cxInputs(t *testing.T) {
	if pgHash(t, cxRoot+"data.sha256") != cxManifest {
		t.Fatal("new manifest")
	}
	b, e := os.ReadFile(cxRoot + "data.sha256")
	mustWiki(e)
	for _, p := range []string{"names.csv", "orders.csv", "natural.jsonl", "sources.csv"} {
		path := cxRoot + p
		if !strings.Contains(string(b), pgHash(t, path)+"  "+path+"\n") {
			t.Fatal("input mismatch", p)
		}
	}
	for _, seed := range pgSeeds {
		if !strings.Contains(string(mustCXOrders(t, cxRoot)), crHash(cxOrder(seed))) {
			t.Fatal("order", seed)
		}
	}
}
func mustCXOrders(t *testing.T, dir string) string {
	b, e := os.ReadFile(dir + "orders.csv")
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(b), crHash(cxGroups())) {
		t.Fatal("test questions")
	}
	return string(b)
}
