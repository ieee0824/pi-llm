package train

import (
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

// This experiment reuses qGroup's four crossed questions, but the answer is
// now a variable-length string. Each example has an explicit answer boundary.
const (
	namesRoot             = "build/yamanote-names/"
	namesArchive          = "experiments/2026-12-21-yamanote-names/"
	namesFirst            = "健博浩勇剛聡優智孝康宏修"
	namesLast             = "太郎介司平也彦志樹哉輔吾"
	namesSteps            = 12288
	namesResumeSeedOffset = 1000
	namesStop             = "。"
)

var namesKinds = []string{"A", "B", "C", "D", "E"}
var namesParts = []string{"train", "dev", "test", "reserve"}

type namesSet map[string][]qPair

func namesKey(p qPair) qPair {
	if p[1] < p[0] {
		return qPair{p[1], p[0]}
	}
	return p
}

// Partition the 12 x 12 grid into cyclic diagonals. Offsets 0..7 are
// familiar. The other four belong only to dev, test (two), or reserve.
func namesGrid(i, off int) string {
	return string([]rune{[]rune(namesFirst)[i%12], []rune(namesLast)[(i+off)%12]})
}

func namesPairs() namesSet {
	data := namesSet{}
	add := func(split, kind string, p qPair) { data[split+kind] = append(data[split+kind], p) }
	for j, round := range qRounds() {
		part := "train"
		switch {
		case j >= 17:
			part = "reserve"
		case j >= 12:
			part = "test"
		case j >= 10:
			part = "dev"
		}
		for _, p := range round {
			add(part, "A", p)
		}
	}

	// The two tests have exactly the same characters, including position
	// and roles. Exchange only the second characters between the two people.
	// For d=2..5 the two familiar offsets are d-2 and 9-d, covering 0..7.
	used := map[qPair]bool{}
	var pool []string
	for i := range 12 {
		for d := 2; d <= 5; d++ {
			known := qPair{namesGrid(i, d-2), namesGrid(i+d, 9-d)}
			novel := qPair{namesGrid(i, 9), namesGrid(i+d, 10)}
			add("test", "B", known)
			used[namesKey(known)] = true
			add("test", "E", novel)
			add("dev", "E", qPair{namesGrid(i, 8), namesGrid(i+d-1, 8)})
			add("reserve", "E", qPair{namesGrid(i, 11), namesGrid(i+d-1, 11)})
		}
		for j := range 8 {
			pool = append(pool, namesGrid(i, j))
		}
	}
	rng := rand.New(rand.NewPCG(20261221, 2))
	shuffle := func(a []string) { rng.Shuffle(len(a), func(i, j int) { a[i], a[j] = a[j], a[i] }) }
	// Make disjoint perfect matchings for B. Redraw a round if the last
	// people cannot be paired. Combinations in the test are excluded first.
	for _, part := range []string{"train", "train", "train", "train", "dev", "reserve"} {
		for attempt := 0; ; attempt++ {
			if attempt > 1000 {
				panic("B matching")
			}
			shuffle(pool)
			var pairs []qPair
			for j := 0; j < len(pool); j += 2 {
				for k := j + 1; k < len(pool); k++ {
					p := qPair{pool[j], pool[k]}
					a, b := []rune(p[0]), []rune(p[1])
					if a[0] == b[0] || a[1] == b[1] || used[namesKey(p)] {
						continue
					}
					pool[j+1], pool[k] = pool[k], pool[j+1]
					pairs = append(pairs, p)
					break
				}
				if len(pairs) != j/2+1 {
					break
				}
			}
			if len(pairs) != 48 {
				continue
			}
			for _, p := range pairs {
				add(part, "B", p)
				used[namesKey(p)] = true
			}
			break
		}
	}
	// Within each row (C) or column (D), use all seven round-robin
	// matchings of the eight familiar names, in independent random orders.
	for _, kind := range []string{"C", "D"} {
		for i := range 12 {
			var names []string
			for j := range 8 {
				x := i
				if kind == "D" {
					x = (12 + i - j) % 12
				}
				names = append(names, namesGrid(x, j))
			}
			shuffle(names)
			for _, part := range []string{"train", "train", "train", "train", "dev", "test", "reserve"} {
				for j := range 4 {
					add(part, kind, qPair{names[j], names[7-j]})
				}
				last := names[7]
				copy(names[2:], names[1:7])
				names[1] = last
			}
		}
	}
	return data
}

func (data namesSet) groups(part, kind string) []qGroup {
	key := part + kind
	items := "傘箱"
	pairs := data[key]
	switch part {
	case "train":
		items = qItems
	case "dev":
		items = "本鍵"
	case "seen":
		// Keep the same number of pairs and name frequencies as test.
		// For C and D, take a whole matching for each shared character.
		tr := data["train"+kind]
		switch kind {
		case "A":
			pairs = tr[:50]
		case "B":
			pairs = tr[:48]
		case "C", "D":
			for block := range slices.Chunk(tr, 16) {
				pairs = append(pairs, block[:4]...)
			}
		case "E":
			return nil
		}
	case "test", "reserve":
	default:
		panic("unknown split")
	}
	var out []qGroup
	for _, p := range pairs {
		for _, x := range items {
			for _, rev := range []bool{false, true} {
				out = append(out, qGroup{key, p, string(x), rev})
			}
		}
	}
	return out
}

func (data namesSet) schedule(seed int) [][4]qGroup {
	rng := rand.New(rand.NewPCG(uint64(seed), 12288))
	stream := make([][4]qGroup, namesSteps)
	for k, kind := range namesKinds[:4] {
		groups := data.groups("train", kind)
		for i := range stream {
			if i%len(groups) == 0 {
				rng.Shuffle(len(groups), func(i, j int) { groups[i], groups[j] = groups[j], groups[i] })
			}
			stream[i][k] = groups[i%len(groups)]
		}
	}
	return stream
}

// Only positions from the final prompt token to the final name token
// predict labels. The period itself is never an input for this example.
func namesBatch(c pixelCodec, groups []qGroup) ([][]symbol, []int, int) {
	var seq [][]symbol
	var prefix []int
	n := 0
	for _, r := range groups {
		for j := range 4 {
			x, y := c.encode(r.prompt(j)), c.encode(r.answer(j)+namesStop)
			prefix = append(prefix, len(x))
			seq = append(seq, append(x, y...))
			n += len(y)
		}
	}
	return seq, prefix, n
}

// Within each of the four passes over B..D, hide half of each kind.
// For a given group the hidden and visible presentations alternate.
func namesMasks(stream [][4]qGroup) [][4]bool {
	next := make(map[qGroup]bool)
	masks := make([][4]bool, len(stream))
	for i, batch := range stream {
		for k := 1; k < len(batch); k++ {
			group := batch[k]
			hide, ok := next[group]
			if !ok {
				hide = i%2 == 1
			}
			masks[i][k] = hide
			next[group] = !hide
		}
	}
	return masks
}

func namesHistory(c pixelCodec, batch [][]symbol, ctx []int, mask [4]bool) [][]symbol {
	replacement, ok := c.ids['□']
	if !ok || mask[0] || len(batch) != 16 {
		panic("invalid masked history")
	}
	input := slices.Clone(batch)
	for i, seq := range batch {
		if mask[i/4] {
			if len(seq)-ctx[i] != 3 {
				panic("mask requires a two-character name and period")
			}
			input[i] = slices.Clone(seq)
			input[i][ctx[i]][0] = replacement
		}
	}
	return input
}

func namesCheckPairs(t *testing.T, data namesSet) {
	t.Helper()
	nPairs := map[string][5]int{"train": {100, 192, 192, 192, 0}, "dev": {20, 48, 48, 48, 48}, "test": {50, 48, 48, 48, 48}, "reserve": {20, 48, 48, 48, 48}}
	used := map[qPair]string{}
	prompts := map[string]bool{}
	known := map[string]bool{}
	novel := map[string]string{}
	for _, part := range namesParts {
		for k, kind := range namesKinds {
			key := part + kind
			pairs := data[key]
			if len(pairs) != nPairs[part][k] {
				t.Fatal(key, len(pairs))
			}
			if len(pairs) == 0 {
				continue
			}
			freq := map[string]int{}
			var positions = [2]map[rune]int{{}, {}}
			for i, p := range pairs {
				if prev := used[namesKey(p)]; prev != "" || p[0] == p[1] {
					t.Fatal(key, "duplicate", p, prev)
				}
				used[namesKey(p)] = key
				for _, n := range p {
					freq[n]++
					if kind == "A" {
						if utf8.RuneCountInString(n) != 1 || !strings.Contains(qNames, n) {
							t.Fatal(key, n)
						}
						continue
					}
					v := []rune(n)
					if len(v) != 2 || !strings.ContainsRune(namesFirst, v[0]) || !strings.ContainsRune(namesLast, v[1]) {
						t.Fatal(n)
					}
					for j, x := range v {
						positions[j][x]++
					}
					if part == "train" {
						known[n] = true
					}
					if kind == "E" {
						if known[n] || (novel[n] != "" && novel[n] != part) {
							t.Fatal("name leak", part, n)
						}
						novel[n] = part
					} else if !known[n] {
						t.Fatal("unknown familiar name", n)
					}
				}
				if kind != "A" {
					a, b := []rune(p[0]), []rune(p[1])
					if (a[0] == b[0]) != (kind == "C") || (a[1] == b[1]) != (kind == "D") {
						t.Fatal(key, p)
					}
					if key == "testE" && data["testB"][i] != (qPair{string(a[0]) + string(b[1]), string(b[0]) + string(a[1])}) {
						t.Fatal("unmatched B/E", p)
					}
				}
			}
			count := 96
			if kind == "A" {
				count = 20
			} else {
				for _, m := range positions {
					if len(m) != 12 {
						t.Fatal(key, "missing letter")
					}
					for _, n := range m {
						if n*12 != len(pairs)*2 {
							t.Fatal(key, "unbalanced letters")
						}
					}
				}
			}
			if kind == "E" {
				count = 12
				if part == "test" {
					count = 24
				}
			}
			if len(freq) != count {
				t.Fatal(key, "names", len(freq))
			}
			for _, n := range freq {
				if n*count != len(pairs)*2 {
					t.Fatal("unbalanced names", key, n)
				}
			}
			for _, r := range data.groups(part, kind) {
				for j := range 4 {
					p := r.prompt(j)
					a, b := r.Names[j/2], r.Names[1-j/2]
					if prompts[p] || !strings.Contains(p, a+"が") || !strings.Contains(p, b+"に") || (strings.Index(p, b) < strings.Index(p, a)) != r.Reverse ||
						(r.answer(j) == a) != (j%2 == 0) || r.answer(j) == r.answer(j^1) ||
						strings.HasSuffix(p, "受け取ったのは") != (j%2 == 1) {
						t.Fatal("question", p, r.answer(j))
					}
					prompts[p] = true
				}
			}
		}
	}
	if len(known) != 96 || len(novel) != 48 {
		t.Fatal("grid", len(known), len(novel))
	}
	// Include every target and boundary when checking the training text.
	for _, kind := range namesKinds[:4] {
		for _, r := range data.groups("train", kind) {
			for j := range 4 {
				s := []rune(r.prompt(j) + r.answer(j) + namesStop)
				for i := 1; i < len(s); i++ {
					if novel[string(s[i-1:i+1])] != "" {
						t.Fatal("held-out substring", string(s))
					}
				}
			}
		}
	}
}

func TestRailNamesSplit(t *testing.T) {
	data := namesPairs()
	namesCheckPairs(t, data)
	for _, seed := range qSeeds {
		namesCheckSchedule(t, data, seed)
		namesCheckSchedule(t, data, seed+namesResumeSeedOffset)
	}
}

func namesCheckSchedule(t *testing.T, data namesSet, seed int) {
	t.Helper()
	s := data.schedule(seed)
	masks := namesMasks(s)
	if len(s) != namesSteps {
		t.Fatal("training length")
	}
	for k, kind := range namesKinds[:4] {
		freq := map[qGroup]int{}
		hidden := map[qGroup]int{}
		var totals [4]int
		for i, b := range s {
			freq[b[k]]++
			if masks[i][k] {
				hidden[b[k]]++
				totals[i/3072]++
			}
		}
		for _, n := range totals {
			if n != 1536*qBool(k > 0) {
				t.Fatal("mask frequency", kind, n)
			}
		}
		for _, r := range data.groups("train", kind) {
			n := freq[r]
			if (k == 0 && (n != 7 && n != 8)) || (k > 0 && (n != 4 || hidden[r] != 2)) {
				t.Fatal(seed, r, n)
			}
		}
	}
}

func TestRailNamesBoundary(t *testing.T) {
	// This regression test does not require the large local checkpoints.
	c := codec("A", "太郎一がに本を渡した。のは受け取っ勇博□")
	c.Loop = "W2"
	if qSingle(c, "勇")[0] != c.ids['勇'] {
		t.Fatal("single character")
	}
	for _, input := range []string{"太郎", "太一", "外", ""} {
		t.Run("reject_"+input, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("silently truncated", input)
				}
			}()
			qSingle(c, input)
		})
	}
	groups := []qGroup{{"A", qPair{"勇", "博"}, "本", false}, {"C", qPair{"太郎", "太一"}, "本", true}}
	b, ctx, n := namesBatch(c, groups)
	if n != 20 || len(b) != 8 {
		t.Fatal("labels", n)
	}
	for i, s := range b {
		r := groups[i/4]
		if !slices.Equal(s[:ctx[i]], c.encode(r.prompt(i%4))) || !slices.Equal(s[ctx[i]:], c.encode(r.answer(i%4)+"。")) {
			t.Fatal(i, "boundary")
		}
	}
	m := c.model(42, 16, 24)
	m.attachQuery(queryValue, 42)
	for _, r := range groups {
		for j, s := range namesBundle(m, c, r) {
			prompt := r.prompt(j)
			alt := namesPredict(decoder(m, c), prompt, r.answer(j^1), r.answer(j))
			if s.out != alt.out || s.gold != alt.alt || s.alt != alt.gold {
				t.Fatal("candidate leak", r, s, alt)
			}
			if r.Set == "C" && (s.gold[0] != s.alt[0] || s.gold[1] == s.alt[1] || s.margin() == 0) {
				t.Fatal("answer truncated", s)
			}
		}
	}
}

func namesMaterial(t *testing.T, data namesSet, c pixelCodec) string {
	t.Helper()
	var hashes strings.Builder
	for _, part := range namesParts {
		var buf strings.Builder
		for _, kind := range namesKinds {
			for _, r := range data.groups(part, kind) {
				for j := range 4 {
					x, y := r.prompt(j), r.answer(j)+namesStop
					if c.ids != nil {
						for _, z := range x + y {
							if _, ok := c.ids[z]; !ok {
								t.Fatal("OOV", string(z), x, y)
							}
						}
					}
					b, e := json.Marshal([]string{r.id(), fmt.Sprint(j), x, y})
					mustWiki(e)
					fmt.Fprintln(&buf, string(b))
				}
			}
		}
		path := namesRoot + part + ".jsonl"
		fmt.Fprintf(&hashes, "%x  %s\n", sha256.Sum256([]byte(buf.String())), path)
		mustWiki(os.WriteFile(path, []byte(buf.String()), 0644))
	}
	hashes.WriteString(namesOrderHashes(data, 0))
	return hashes.String()
}

// Keep the original material manifest intact. The follow-up uses a
// different order, with identical examples and the same per-step budget.
func namesOrderHashes(data namesSet, offset int) string {
	var hashes strings.Builder
	for _, id := range qSeeds {
		seed := id + offset
		var buf strings.Builder
		for _, b := range data.schedule(seed) {
			for _, r := range b {
				fmt.Fprintln(&buf, r.id())
			}
		}
		path := fmt.Sprintf("%sorder-%d.txt", namesRoot, seed)
		fmt.Fprintf(&hashes, "%x  %s\n", sha256.Sum256([]byte(buf.String())), path)
		mustWiki(os.WriteFile(path, []byte(buf.String()), 0644))
	}
	return hashes.String()
}

func TestRailNamesMaterial(t *testing.T) {
	t.Chdir("../..")
	mustWiki(os.MkdirAll(namesRoot, 0755))
	manifest := namesMaterial(t, namesPairs(), pixelCodec{})
	archive, e := os.ReadFile(namesArchive + "materials.sha256")
	if e != nil || !slices.Equal(archive, []byte(manifest)) {
		t.Fatal("changed materials", e)
	}
	long := namesOrderHashes(namesPairs(), namesResumeSeedOffset)
	mustWiki(os.WriteFile(namesRoot+"continuation.sha256", []byte(long), 0644))
	archive, e = os.ReadFile(namesArchive + "continuation.sha256")
	if e != nil || string(archive) != long {
		t.Fatal("changed continuation order", e)
	}
}
