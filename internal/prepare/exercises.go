package prepare

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ieee0824/pi-llm/internal/replay"
)

type record map[string]any

func jsonLines(name string, rows []record) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for _, row := range rows {
		if e := enc.Encode(row); e != nil {
			return e
		}
	}
	return save(name+".jsonl", b.Bytes())
}

func exercises() error {
	data, lex, e := replay.BoxRows()
	if e != nil {
		return e
	}
	var identity []record
	seen := map[[3]int]bool{}
	for _, part := range []string{"train", "dev", "pair", "color", "both"} {
		var rows []record
		for _, r := range data[part] {
			var p strings.Builder
			for _, i := range r[:12] {
				p.WriteString(lex[i])
			}
			rows = append(rows, record{"prompt": p.String(), "answer": lex[r[12]], "ids": r})
			a, b, q := r[0], r[4], r[10]
			key := [3]int{a, b, q}
			if (part == "train" || part == "pair") && !seen[key] {
				seen[key] = true
				y := 1
				if q == b {
					y = 2
				}
				ids := []int{a, 19, 19, 19, b, 19, 19, 19, 19, 19, q, 18, 21 + y}
				identity = append(identity, record{"prompt": fmt.Sprintf("一人目は%s。二人目は%s。%sは何人目？", lex[a], lex[b], lex[q]), "answer": y, "split": part, "ids": ids})
			}
		}
		if e = jsonLines("relations/"+part, rows); e != nil {
			return e
		}
	}
	if e = jsonLines("identity/identity", identity); e != nil {
		return e
	}
	if e = swaps(); e != nil {
		return e
	}
	if e = kin(); e != nil {
		return e
	}
	for i, part := range []string{"train", "gate", "test"} {
		if e = jsonLines("phrase/"+part, diary(i, []int{12000, 1024, 960}[i])); e != nil {
			return e
		}
	}
	return nil
}

func swaps() error {
	var rows [][]int
	for a := range 12 {
		for b := range 12 {
			if a/2 == b/2 {
				continue
			}
			for x := range 12 {
				if x/2 != a/2 && x/2 != b/2 {
					rows = append(rows, []int{a, b, 18, a, b}, []int{a, b, 18, b, a}, []int{a, b, 18, x, x})
				}
			}
		}
	}
	for a := range 12 {
		for c := 12; c < 18; c++ {
			for q := range 12 {
				if a/2 != q/2 {
					for range 2 {
						rows = append(rows, []int{a, c, 18, a, c}, []int{a, c, 18, q, q})
					}
				}
			}
		}
	}
	if e := saveJSON("multi/local", rows); e != nil {
		return e
	}
	for n := 3; n <= 6; n++ {
		for _, k := range []int{0, 1, 2, 4, 8, 16} {
			if e := saveJSON(fmt.Sprintf("multi/test-%d-%d", n, k), replay.SwapRows(n, k)); e != nil {
				return e
			}
		}
	}
	for _, seed := range []int{41, 42, 43} {
		rng := replay.NewRandom(8600 + seed)
		direct := make([][]int, 1755*64)
		for i := range direct {
			ps := rng.Sample(six, 3)
			for j := range ps {
				ps[j] = 2*ps[j] + rng.Below(2)
			}
			shuffle(rng, ps)
			cs := rng.Sample([]int{12, 13, 14, 15, 16, 17}, 3)
			var owners [12]int
			row := make([]int, 0, 15)
			for j, p := range ps {
				owners[p] = cs[j]
				row = append(row, p, cs[j])
			}
			for range 2 {
				s := rng.Sample(ps, 2)
				a, b := s[0], s[1]
				owners[a], owners[b] = owners[b], owners[a]
				row = append(row, a, b)
			}
			q := ps[rng.Below(3)]
			direct[i] = append(row, 18, q, owners[q])
		}
		if e := saveJSON(fmt.Sprintf("multi/direct-%d", seed), direct); e != nil {
			return e
		}
		// Trace labels undo the last exchange first, then resolve the color.
		for i, row := range direct {
			q, answer := row[11], row[12]
			trace := row[:12]
			for _, j := range []int{8, 6} {
				switch q {
				case row[j]:
					q = row[j+1]
				case row[j+1]:
					q = row[j]
				}
				trace = append(trace, q)
			}
			direct[i] = append(trace, answer)
		}
		if e := saveJSON(fmt.Sprintf("multi/trace-%d", seed), direct); e != nil {
			return e
		}
		rng = replay.NewRandom(seed)
		for i := range direct {
			direct[i] = rows[int(rng.Uniform()*float64(len(rows)))]
		}
		if e := saveJSON(fmt.Sprintf("multi/step-%d", seed), direct); e != nil {
			return e
		}
	}
	return nil
}

var six = []int{0, 1, 2, 3, 4, 5}

func diary(split, n int) []record {
	people, places, times := []rune("凛澪杏結葵楓"), []rune("森海山庭家浜"), []rune("朝昼夕夜")
	acts := strings.Fields("鳥を眺め 貝を集め 星を見 花を植え 本を調べ 砂を固め")
	r := replay.NewRandom(730 + split)
	seen := map[string]bool{}
	var rows []record
	for len(rows) < n {
		p := r.Sample(six, 4)
		s := 2 * r.Below(2)
		i := r.Below(4)
		options := []int{}
		for _, k := range []int{-1, 1} {
			if i-k >= 0 && i-k < 4 {
				options = append(options, k)
			}
		}
		step := options[r.Below(len(options))]
		route := r.Sample(six, 4)
		place := route[i]
		if ((p[s+1]+i+place)%6 == 0) != (split == 2) {
			continue
		}
		style := r.Below(2)
		prompt := fmt.Sprintf("%cの姉は%c。%cの姉は%c。", people[p[0]], people[p[1]], people[p[2]], people[p[3]])
		for j, x := range route {
			if j > 0 {
				prompt += "、"
			}
			prompt += string(times[j]) + "は" + string(places[x])
		}
		prompt += fmt.Sprintf("。%cの姉の%s（%cの%c）：", people[p[s]], []string{"日記", "予定"}[style], times[i-step], []rune("前次")[(step+1)/2])
		if seen[prompt] {
			continue
		}
		seen[prompt] = true
		ans := fmt.Sprintf("%c、%cは%cで%s%c。", times[i], people[p[s+1]], places[place], acts[place], []rune("たる")[style])
		roles := []int{2, 0, 1, 0, 2, 0}
		for range acts[place] {
			roles = append(roles, 3)
		}
		rows = append(rows, record{"prompt": prompt, "answer": ans, "roles": append(roles, 0, 0, 0)})
	}
	return rows
}

func kin() error {
	words, rels := replay.KinVocabulary()
	desc := func(a, b, t int) string { return words[a] + "の" + rels[t-12] + "は" + words[b] + "。" }
	var pools [4][]record
	for _, rule := range [][5]int{{12, 6, 9, 0, 6}, {13, 0, 9, 9, 12}, {14, 0, 6, 0, 6}} {
		t := rule[0]
		for a := rule[1]; a < rule[2]; a++ {
			for b := rule[3]; b < rule[4]; b++ {
				if a == b || replay.HeldPair(a, b) {
					continue
				}
				for u := 12; u <= 14; u++ {
					for q := range 12 {
						if replay.HeldPair(a, q) || replay.HeldPair(b, q) {
							continue
						}
						k, y := 0, q
						if a != q {
							k += 2
						}
						if u != t {
							k++
						}
						if k == 0 {
							y = b
						}
						pools[k] = append(pools[k], record{"fact": desc(a, b, t), "query": words[q] + "の" + rels[u-12], "update": words[y], "ids": []int{a, b, t, u, 18, q, y}})
					}
				}
			}
		}
	}
	if e := jsonLines("kin/train", slices.Concat(pools[:]...)); e != nil {
		return e
	}
	const o, l, p = 12, 13, 14
	paths := [][]int{{o}, {l}, {p}, {p, p}, {p, p, p}, {p, p, p, p, p}, {o, l}, {p, l}, {o, p}, {o, p, l}, {o, p, p, l}, {o, p, p, p, p, p, l}}
	var tests [2][]record
	for i, path := range paths {
		rng := replay.NewRandom(8801 + i)
		for accepted := 0; accepted < 288; {
			family := rng.Sample(six, 6)
			q := family[0]
			if path[0] == o || i == 1 && accepted%2 == 1 {
				q = 6 + rng.Below(3)
			}
			owner := family[0]
			if path[0] != o {
				owner = rng.Below(6)
			}
			var facts [][]int
			for a := 6; a < 9; a++ {
				b := owner
				if a != q {
					b = rng.Below(6)
				}
				facts = append(facts, []int{a, b, o})
			}
			for j := range 5 {
				facts = append(facts, []int{family[j], family[j+1], p})
			}
			for a := range 9 {
				facts = append(facts, []int{a, 9 + rng.Below(3), l})
			}
			chain := replay.Trace(facts, q, path)
			unseen := false
			for j := range path {
				unseen = unseen || replay.HeldPair(chain[j], chain[j+1])
			}
			last := chain[len(chain)-1]
			if !unseen || len(path) > 1 && path[len(path)-1] == l && facts[8+q][1] == last {
				continue
			}
			// Old ownership and location values must precede their replacements.
			var older [][]int
			for _, f := range facts {
				if f[2] == p {
					continue
				}
				b := 0
				if f[2] == o {
					b = rng.Below(5)
				} else {
					b = 9 + rng.Below(2)
				}
				if b >= f[1] {
					b++
				}
				older = append(older, []int{f[0], b, f[2]})
			}
			facts = append(facts, older...)
			shuffle(rng, facts)
			for _, v := range older {
				a, b := -1, -1
				for j, f := range facts {
					if f[0] == v[0] && f[2] == v[2] {
						if f[1] == v[1] {
							a = j
						} else {
							b = j
						}
					}
				}
				if a > b {
					facts[a], facts[b] = facts[b], facts[a]
				}
			}
			var names, steps []string
			var prompt strings.Builder
			for _, f := range facts {
				prompt.WriteString(desc(f[0], f[1], f[2]))
			}
			for _, x := range chain {
				names = append(names, words[x])
			}
			for _, x := range path {
				steps = append(steps, rels[x-12])
			}
			question := slices.Clone(path)
			slices.Reverse(question)
			row := record{"facts": facts, "question": append(question, q), "task": strings.Join(steps, "→"), "prompt": prompt.String() + words[q] + "の" + strings.Join(steps, "の") + "は？", "chain": names, "answer": words[last]}
			tests[accepted/144] = append(tests[accepted/144], row)
			accepted++
		}
	}
	for i, n := range []string{"kin/test", "mix4/test"} {
		if e := jsonLines(n, tests[i]); e != nil {
			return e
		}
	}
	return nil
}
