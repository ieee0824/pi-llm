package replay

import (
	"fmt"
	"strings"
)

type box struct{ a, b, x, y, swap, query int }

func (b box) answer() int { return []int{b.x, b.y}[b.swap^b.query] }
func boxData() (map[string][]box, []string) {
	s := file[struct {
		Tokens []string
		Cells  map[string][][4]int
	}]("ja/relations/splits.json")
	data := map[string][]box{}
	seen := map[[4]int]bool{}
	pairs, bindings := map[[2]int]bool{}, map[[2]int]bool{}
	for _, part := range splits {
		for _, c := range s.Cells[part] {
			a, b, u, v := c[0], c[1], c[2], c[3]
			require(!seen[c] && 0 <= a && a < b && b < 12 && 12 <= u && u < v && v < 18, "bad cell %v", c)
			seen[c] = true
			pair := [2]int{a, b}
			if part == "train" {
				pairs[pair] = true
			}
			require(!pairs[pair] == (part == "pair" || part == "both"), "pair leakage %v", c)
			for _, name := range c[:2] {
				for _, color := range c[2:] {
					k := [2]int{name, color}
					if part == "train" {
						bindings[k] = true
					}
					require(!bindings[k] == (part == "color" || part == "both"), "color leakage %v", c)
				}
			}
			for i := range 16 {
				people, colors := [2]int{a, b}, [2]int{u, v}
				j, k := i>>3, (i>>2)&1
				data[part] = append(data[part], box{people[j], people[1-j], colors[k], colors[1-k], i >> 1 & 1, i & 1})
			}
		}
	}
	require(len(pairs) == 60 && len(bindings) == 48 && len(s.Tokens) == 24, "bad split")
	return data, s.Tokens
}
func (p *report) boxes() {
	data, lex := boxData()
	runs := map[string]map[string]prediction{}
	for _, identity := range []bool{false, true} {
		exp := "relations"
		n := 250
		if identity {
			exp = "identity"
			n = 42
		}
		results := table(exp+"/results", n)
		for _, r := range results {
			key := runKey(r, identity)
			if runs[key] == nil {
				runs[key] = obs[map[string]prediction](p, key)
			}
			seed, model, mode := r["seed"], r["model"]+" · d"+r["width"], r["schedule"]
			parts := []string{r["split"]}
			if identity {
				mode = r["mode"]
				model = r["model"]
				parts = []string{"pair", "color", "both", "train"}
			}
			for _, part := range parts {
				examples := data[part]
				s := runs[key][part]
				total := len(examples)
				require(len(s.Predictions) == total && (len(s.Steps) == 0 || len(s.Steps) == total), "missing predictions %s/%s", key, part)
				var hits, swap, valid, perfect, person, source, block int
				var groups [6]int
				for i, b := range examples {
					y := s.Predictions[i]
					require(y >= 0 && y < len(lex), "invalid answer %s", key)
					ok := bit(y == b.answer())
					hits += ok
					swap += b.swap * ok
					groups[b.a/2] += ok
					valid += bit(y == b.x || y == b.y)
					block += ok
					if i%16 == 15 {
						perfect += bit(block == 16)
						block = 0
					}
					if len(s.Steps) > 0 {
						v := s.Steps[i]
						require(len(v) == 2, "bad steps")
						person += bit(v[0] == 22+b.query)
						source += bit(v[1] == 22+(b.query^b.swap))
					}
					if part == "pair" && (i < 3 || ok == 0) {
						prompt := fmt.Sprintf("%sの箱は%s。%sの箱は%s。%s。%sの箱は？", lex[b.a], lex[b.x], lex[b.b], lex[b.y], lex[21-b.swap], lex[[]int{b.a, b.b}[b.query]])
						p.example(sample{exp, mode, model, seed, prompt, lex[b.answer()], lex[y]})
					}
				}
				p.add(exp, part, mode, model, seed, hits, total, rescored)
				if !identity {
					r.eq("n", total)
					r.eq("correct", hits)
					for k, val := range map[string]int{"accuracy": hits, "stay": 2 * (hits - swap), "swap": swap * 2, "either_color": valid, "all16": 16 * perfect, "person": person, "source": source} {
						if r[k] != "" {
							r.verify(k, float64(val)/float64(total))
						}
					}
				} else if part != "pair" {
					r.verify(part, float64(hits)/float64(total))
				} else {
					r.eq("answer576", hits)
					r.eq("person576", person)
					r.verify("all16", float64(perfect)/36)
					p.add(exp, "単独照合", mode, model, seed, r.i("identity24"), 24, saved)
					if r["full15840"] != "" {
						p.add(exp, "全組", mode, model, seed, r.i("full15840"), 15840, saved)
					}
				}
				if part == "pair" {
					for j, h := range groups {
						if identity {
							r.eq(fmt.Sprintf("pair%d_96", j), h)
						}
						p.add(exp, "ペア別 · "+mode, lex[j*2]+"・"+lex[j*2+1], model, seed, h, 96, rescored)
					}
					p.add(exp, "16問完答", mode, model, seed, perfect, total/16, rescored)
					if len(s.Steps) > 0 {
						p.add(exp, "人物照合", mode, model, seed, person, total, rescored)
						p.add(exp, "元の箱", mode, model, seed, source, total, rescored)
					}
				}
			}
		}
	}
	for _, width := range []string{"8", "16", "32", "64"} {
		n := 6
		if width == "32" {
			n = 2
		}
		for _, r := range table("relations/probe_"+width, n) {
			k := "relations/refine5/" + r["model"] + "_" + width + "_" + r["seed"]
			hit := 0
			for i, y := range runs[k]["pair"].Predictions {
				hit += bit(data["pair"][i].answer() == y)
			}
			r.eq("free_correct", hit)
			for _, col := range strings.Fields("free_correct given_person_correct inverted_person_correct followed_first_step") {
				p.add("relations", "介入", col, r["model"]+" · d"+width, r["seed"], r.i(col), r.i("n"), saved)
			}
		}
	}
	for _, r := range table("identity/bounds", 6) {
		for _, k := range []string{"assigned576", "worst576", "worst_single96"} {
			n := 576
			if k == "worst_single96" {
				n = 96
			}
			p.add("identity", "割当", k, r["model"], r["seed"], r.i(k), n, saved)
		}
	}
}

// BoxRows expands the fixed split manifest in the original counterfactual order.
func BoxRows() (rows map[string][][]int, lex []string, err error) {
	defer guard(&err)
	data, tokens := boxData()
	rows = map[string][][]int{}
	for part, boxes := range data {
		for _, b := range boxes {
			q := []int{b.a, b.b}[b.query]
			rows[part] = append(rows[part], []int{b.a, 18, b.x, 19, b.b, 18, b.y, 19, 21 - b.swap, 19, q, 18, b.answer()})
		}
	}
	return rows, tokens, nil
}
