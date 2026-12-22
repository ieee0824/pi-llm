//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	gdRoot     = "build/gap-length/"
	gdArchive  = "experiments/2026-12-22-gap-length/"
	gdManifest = "880fe6b400a9ff84e53251a1f68f483a7074ad814c7867cceebe20e6e765e37f"
	gdSize     = 96
)

var gdArms = []string{"Cross", "Narrow", "Wide"}
var gdTraining = [2][8]string{
	{"", "", "天気は、晴れだった。", "鳥が空を飛んでいた。", "この日は、空に白い雲が出ていた。", "しばらくの間、誰も話さなかった。", "朝の光が窓から部屋に入ってきた。", "その家の庭には、花が咲いていた。"},
	{"", "", "天気は晴れだった。", "鳥が、空を飛んでいた。", "この日は空に雲が出ていた。", "しばらくの間、誰も話さなかった。", "朝の光が、窓から部屋に入ってきた。", "その家の庭には、白い花が咲いていた。"},
}

type gdGap struct {
	Family string
	N      int
	Text   string
}

var gdProbe = []gdGap{
	{"past", 14, cxGap}, {"past", 15, "それは、ずっと昔の出来事です。"}, {"past", 16, "それは、ずっと昔の出来事だった。"},
	{"record", 14, "この話は古い本に残っている。"}, {"record", 15, "この話は古い日記に残っている。"}, {"record", 16, crGap},
}
var gdFresh = []gdGap{
	{"memory", 14, "昔のことだが今も覚えている。"}, {"memory", 15, "昔のことだが、今も覚えている。"}, {"memory", 16, "昔のことだが、今でも覚えている。"},
	{"sound", 14, "遠くからは犬の声が聞こえた。"}, {"sound", 15, "遠くからは、犬の声が聞こえた。"}, {"sound", 16, "遠くからは犬の声が聞こえていた。"},
	{"rain", 19, "その日の朝は、町中に冷たい雨が降った。"}, {"rain", 20, "その日の朝には、町中に冷たい雨が降った。"},
}

func gdOrder(seed int, arm string) []crGroup {
	rows := cxOrder(seed)
	if arm == "Cross" {
		return rows
	}
	idx := slices.Index(gdArms, arm) - 1
	rng := rand.New(rand.NewPCG(2026122251, uint64(seed)))
	for start := 0; start < len(rows); start += 8 {
		for j, k := range rng.Perm(8) {
			rows[start+j].Gap = gdTraining[idx][k]
		}
	}
	return rows
}

// Bipartite matching of the same 48 novel names, excluding every unordered
// pair already used, including the names in the two-sentence task.
func gdPairs() []qPair {
	old := map[qPair]bool{}
	for _, list := range namesPairs() {
		for _, p := range list {
			old[namesKey(p)] = true
		}
	}
	for _, list := range [][]cxPair{cxPairs(), stPairs()} {
		for _, p := range list {
			old[namesKey(p.U)], old[namesKey(p.K)] = true, true
		}
	}
	var names []string
	for i := range 12 {
		for k := 8; k < 12; k++ {
			names = append(names, namesGrid(i, k))
		}
	}
	rng := rand.New(rand.NewPCG(20261222, 909148))
	for range 20 {
		rng.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
		var matching [24]int
		var assign func(int, *[24]bool) bool
		assign = func(i int, visited *[24]bool) bool {
			for j, b := range names[24:] {
				a := names[i]
				x, y := []rune(a), []rune(b)
				if visited[j] || x[0] == y[0] || x[1] == y[1] || old[namesKey(qPair{a, b})] {
					continue
				}
				visited[j] = true
				if matching[j] == 0 || assign(matching[j]-1, visited) {
					matching[j] = i + 1
					return true
				}
			}
			return false
		}
		n := 0
		for i := range 24 {
			if assign(i, &[24]bool{}) {
				n++
			}
		}
		if n == 24 {
			out := make([]qPair, 24)
			for j, i := range matching {
				out[j] = qPair{names[i-1], names[24+j]}
			}
			rng.Shuffle(24, func(i, j int) { out[i], out[j] = out[j], out[i] })
			return out
		}
	}
	panic("no matching")
}

type gdSet struct {
	Style string
	Gap   gdGap
	Rows  []crGroup
}

func gdSets(probe bool) []gdSet {
	var sets []gdSet
	if probe {
		var base []crGroup
		for _, h := range cxGroups() {
			if h.Kind == "U00" {
				base = append(base, h)
			}
		}
		for _, g := range gdProbe {
			rows := slices.Clone(base)
			for j := range rows {
				rows[j].Gap = g.Text
			}
			sets = append(sets, gdSet{"00", g, rows})
		}
		return sets
	}
	pairs := gdPairs()
	for _, style := range []string{"00", "11", "22"} {
		for _, g := range gdFresh {
			if style == "22" && g.N != 14 || style == "11" && g.N > 16 {
				continue
			}
			var rows []crGroup
			for d, h := range crTemplates {
				for j, n := range pairs {
					f, q := cxWord(d, j, style)
					rows = append(rows, crGroup{"U" + style, h.topic, n, f, g.Text, q})
				}
			}
			sets = append(sets, gdSet{style, g, rows})
		}
	}
	return sets
}
func gdPlan(t *testing.T, c pixelCodec) []byte {
	var data strings.Builder
	fmt.Fprintln(&data, "kind,seed,style,family,gap,groups,insert_chars,longest,sha256")
	check := func(label string, seed int, style, family string, l int, rows []crGroup) int {
		n, w := 0, 0
		for _, h := range rows {
			n += utf8.RuneCountInString(h.Gap)
			for k := range 4 {
				q := h.prompt(k)
				a := h.answer(k)
				s := q + a + "。"
				v := c.encode(s)
				if len(v) != utf8.RuneCountInString(s) || len(v) > 65 || pgText(c, v) != s || slices.ContainsFunc(v, func(z symbol) bool { return z[0] < 256 }) {
					t.Fatalf("out of bounds or byte %d %q", len(v), s)
				}
				if p := apPosition(h, k); p < 0 || !strings.HasPrefix(string([]rune(q)[p:]), a) {
					t.Fatal("alignment", h)
				}
				w = max(w, len(v))
			}
		}
		fmt.Fprintf(&data, "%s,%d,%s,%s,%d,%d,%d,%d,%s\n", label, seed, style, family, l, len(rows), n, w, crHash(rows))
		return n
	}
	bag := func(v []crGroup) map[rune]int {
		counts := map[rune]int{}
		for _, h := range v {
			for _, x := range h.Gap {
				counts[x]++
			}
		}
		return counts
	}
	ref := map[string]bool{}
	for _, h := range crMaterial("train") {
		for _, n := range h.Names {
			ref[n] = true
		}
	}
	for _, seed := range pgSeeds {
		cross, narrow, wide := cxOrder(seed), gdOrder(seed, "Narrow"), gdOrder(seed, "Wide")
		for j, rows := range [][]crGroup{cross, narrow, wide} {
			if len(rows) != 4096 || check(gdArms[j], seed, "-", "-", -1, rows) != 43008 {
				t.Fatal("budget", j)
			}
		}
		for i := 0; i < 4096; i += 8 {
			if !maps.Equal(bag(narrow[i:i+8]), bag(wide[i:i+8])) {
				t.Fatal("changed character counts")
			}
			var lengths [2][]int
			for j := i; j < i+8; j++ {
				for side, g := range [2]crGroup{narrow[j], wide[j]} {
					lengths[side] = append(lengths[side], utf8.RuneCountInString(g.Gap))
					if (narrow[j].Gap == "") != (wide[j].Gap == "") {
						t.Fatal("unmatched blank")
					}
					g.Gap = cross[j].Gap
					if g != cross[j] {
						t.Fatal("question changed", j)
					}
				}
			}
			slices.Sort(lengths[0])
			slices.Sort(lengths[1])
			if !slices.Equal(lengths[0], []int{0, 0, 10, 10, 16, 16, 16, 16}) || !slices.Equal(lengths[1], []int{0, 0, 9, 11, 13, 16, 17, 18}) {
				t.Fatal("lengths", lengths)
			}
		}
	}
	for _, probe := range []bool{true, false} {
		groups := gdSets(probe)
		count, label := 16, "test"
		if probe {
			count, label = 6, "probe"
		}
		if len(groups) != count {
			t.Fatal("sets", len(groups))
		}
		for _, s := range groups {
			if s.Gap.N != utf8.RuneCountInString(s.Gap.Text) || len(s.Rows) != gdSize {
				t.Fatal("size", s.Gap)
			}
			if !probe {
				for _, g := range gdTraining {
					if slices.Contains(g[:], s.Gap.Text) {
						t.Fatal("seen filler")
					}
				}
				for _, p := range gdProbe {
					if p.Text == s.Gap.Text {
						t.Fatal("probe gap")
					}
				}
			}
			for _, h := range s.Rows {
				for _, a := range h.Names {
					if ref[a] {
						t.Fatal("known person", a)
					}
				}
			}
			check(label, 0, s.Style, s.Gap.Family, s.Gap.N, s.Rows)
		}
	}
	return []byte(data.String())
}
func TestGapLengthData(t *testing.T) {
	if os.Getenv("GD_DATA") != "1" {
		t.Skip("GD_DATA=1")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(gdRoot, 0755))
	var names strings.Builder
	fmt.Fprintln(&names, "pair,first,second")
	seen := map[string]bool{}
	for i, v := range gdPairs() {
		for _, z := range v {
			if seen[z] {
				t.Fatal("duplicate name")
			}
			seen[z] = true
		}
		fmt.Fprintf(&names, "%d,%s,%s\n", i, v[0], v[1])
	}
	var manifest strings.Builder
	emit := func(name string, v []byte) {
		path := gdRoot + name
		if old, e := os.ReadFile(path); e == nil && !bytes.Equal(old, v) {
			t.Fatal("changed", name)
		} else if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		mustWiki(os.WriteFile(path, v, 0600))
		fmt.Fprintf(&manifest, "%x  %s\n", sha256.Sum256(v), path)
	}
	emit("plan.csv", gdPlan(t, pgCodec(t)))
	emit("names.csv", []byte(names.String()))
	v := []byte(manifest.String())
	if gdManifest != fmt.Sprintf("%x", sha256.Sum256(v)) {
		t.Fatal("manifest")
	}
	emit("data.sha256", v)
	fmt.Print(manifest.String())
}
func gdInputs(t *testing.T) {
	apInputs(t)
	cxInputs(t)
	if pgHash(t, gdRoot+"data.sha256") != gdManifest {
		t.Fatal("gap input manifest")
	}
	v, e := os.ReadFile(gdRoot + "data.sha256")
	mustWiki(e)
	for _, p := range []string{"plan.csv", "names.csv"} {
		if !strings.Contains(string(v), pgHash(t, gdRoot+p)+"  "+gdRoot+p+"\n") {
			t.Fatal(p)
		}
	}
	plan, e := os.ReadFile(gdRoot + "plan.csv")
	mustWiki(e)
	if !bytes.Equal(plan, gdPlan(t, pgCodec(t))) {
		t.Fatal("scene builder changed")
	}
}
