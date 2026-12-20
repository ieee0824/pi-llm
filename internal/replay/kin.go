package replay

import (
	"slices"
	"strings"
)

type scene struct {
	Task, Prompt, Answer string
	Chain                []string
	Facts                [][]int
	Question             []int
}

var labels = strings.Fields("太郎 花子 翔 葵 蓮 結衣 鍵 本 傘 台所 書斎 玄関")
var rels = []string{"持ち主", "場所", "親"}

func held(a, b int) bool {
	if a > b {
		a, b = b, a
	}
	return a < 6 && b < 6 && a != b && a/2 == b/2 || a < 3 && b == a+6 || a >= 3 && a < 6 && b == a+6 || a >= 6 && a < 9 && b == a+3
}
func trace(facts [][]int, q int, path []int) []int {
	latest := map[[2]int]int{}
	for _, f := range facts {
		require(len(f) == 3 && f[0] >= 0 && f[0] < 12 && f[1] >= 0 && f[1] < 12 && f[0] != f[1] && f[2] >= 12 && f[2] <= 14, "invalid fact %v", f)
		latest[[2]int{f[0], f[2]}] = f[1]
	}
	out := []int{q}
	for _, t := range path {
		dest, ok := latest[[2]int{q, t}]
		require(ok, "missing transition %d/%d", q, t)
		q = dest
		out = append(out, q)
	}
	return out
}
func scenes(exp string, seen map[string]bool) ([]scene, []string) {
	rows := lines[scene]("ja/" + exp + "/test.jsonl")
	require(len(rows) == 1728, "bad scene count")
	var tasks []string
	for i, r := range rows {
		require(len(r.Facts) == 29 && len(r.Question) >= 2 && !seen[r.Prompt], "duplicate or invalid %s/%d", exp, i)
		seen[r.Prompt] = true
		path := slices.Clone(r.Question)
		slices.Reverse(path)
		chain := trace(r.Facts, path[0], path[1:])
		require(len(chain) == len(r.Chain), "bad path")
		unseen := false
		var names []string
		for j, id := range chain {
			require(r.Chain[j] == labels[id], "bad chain %d", i)
			if j > 0 {
				unseen = unseen || held(chain[j-1], id)
				names = append(names, rels[path[j]-12])
			}
		}
		require(unseen && r.Answer == labels[chain[len(chain)-1]] && r.Task == strings.Join(names, "→"), "wrong answer %d", i)
		if i%144 == 0 {
			require(!slices.Contains(tasks, r.Task), "duplicate task")
			tasks = append(tasks, r.Task)
		}
		require(r.Task == tasks[i/144], "bad order")
	}
	return rows, tasks
}
func (p *report) kin(predict Predict) {
	train := lines[struct{ Ids []int }]("ja/kin/train.jsonl")
	require(len(train) == 1476, "bad training set")
	for _, r := range train {
		x := r.Ids
		require(len(x) == 7, "bad training row")
		a, b, q := x[0], x[1], x[5]
		y := q
		if a == q && x[2] == x[3] {
			y = b
		}
		require(y == x[6] && !held(a, b) && !held(a, q) && !held(b, q), "training leak %v", x)
	}
	seen := map[string]bool{}
	rows, tasks := scenes("kin", seen)
	pred := lines[struct {
		Seed    int
		Path    []int
		Outputs [][]int
	}]("ja/kin/predictions.jsonl")
	perms := table("kin/permutation", 36)
	require(len(pred) == 36, "kin predictors")
	for i, r := range table("kin/results", 36) {
		a := pred[i]
		task := tasks[i%12]
		seed := r["seed"]
		require(a.Seed == 41+i/12 && r.i("seed") == a.Seed && r["task"] == task && perms[i]["seed"] == seed && perms[i]["task"] == task && len(a.Outputs) == 144, "kin alignment %d", i)
		r.eq("n", 144)
		for j, key := range []string{"correct", "symmetric", "reverse_query", "wrong_tags"} {
			hits := 0
			for u, v := range a.Outputs {
				s := rows[(i%12)*144+u]
				require(len(v) == 4 && v[j] >= 0 && v[j] < 12, "bad prediction")
				y := labels[v[j]]
				hits += bit(y == s.Answer)
				p.example(sample{"kin", task, key, seed, s.Prompt, s.Answer, y})
			}
			r.eq(key, hits)
			p.add("kin", "正解率", task, key, seed, hits, 144, rescored)
			if predict != nil {
				ids := make([]int, 144)
				for u, v := range a.Outputs {
					ids[u] = v[j]
				}
				p.infer(predict, "kin", task, seed, key, rows[(i%12)*144:(i%12+1)*144], ids)
			}
		}
		p.add("kin", "正解率", task, "random_ids", seed, perms[i].i("random_ids"), 144, saved)
	}
	cases := file[[]struct {
		Variants      [][][]int
		Q             int
		Answers, Pred [][]int
	}]("ja/kin/interventions.json")
	require(len(cases) == 100, "bad interventions")
	var counts [3][5]int
	for _, c := range cases {
		require(len(c.Variants) == 4 && len(c.Pred) == 3 && len(c.Answers) == 4, "bad intervention")
		var correct [3]int
		for j, v := range c.Variants {
			changed := 0
			require(len(v) == len(c.Variants[0]), "invalid intervention size")
			for k, f := range v {
				changed += bit(!slices.Equal(f, c.Variants[0][k]))
			}
			a := trace(v, c.Q, []int{12, 14, 13})
			require(changed == bit(j > 0) && slices.Equal(a, c.Answers[j]) && (a[3] != c.Answers[0][3]) == (j > 0), "bad intervention answer")
			for h, y := range c.Pred {
				require(len(y) == 4, "bad intervention prediction")
				ok := bit(y[j] == a[3])
				counts[h][j] += ok
				correct[h] += ok
			}
		}
		for h, v := range correct {
			counts[h][4] += bit(v == 4)
		}
	}
	for i, r := range table("kin/probes", 3) {
		for j, key := range strings.Fields("original100 owner100 parent100 location100 all_four100") {
			r.eq(key, counts[i][j])
			p.add("kin", "事実の変更", key, "wm", r["seed"], counts[i][j], 100, rescored)
		}
		p.add("kin", "事実の変更", "local", "wm", r["seed"], r.i("local2700"), 2700, saved)
	}
	rows, tasks = scenes("mix4", seen)
	for _, seed := range []string{"41", "42", "43"} {
		answers := file[map[string][]int]("ja/mix4/answers_" + seed + ".json")
		require(len(answers) == 10, "mix4 method count")
		scores := map[string]int{}
		for _, r := range table("mix4/results_"+seed, 120) {
			task, m := r["task"], r["method"]
			k := slices.Index(tasks, task)
			key := task + "/" + m
			_, dup := scores[key]
			require(!dup && k >= 0 && r["seed"] == seed && len(answers[m]) == 1728, "mix4 %s", key)
			r.eq("n", 144)
			hits := 0
			for i := k * 144; i < (k+1)*144; i++ {
				y := answers[m][i]
				require(y >= 0 && y < 12, "invalid answer")
				s := rows[i]
				hits += bit(labels[y] == s.Answer)
				if len(m) == 1 && strings.Contains("ABCD", m) {
					p.example(sample{"mix4", task, m, seed, s.Prompt, s.Answer, labels[y]})
				}
			}
			scores[key] = hits
			r.eq("correct", hits)
			p.add("mix4", "経路別", task, m, seed, hits, 144, rescored)
			if predict != nil {
				p.infer(predict, "mix4", task, seed, m, rows[k*144:(k+1)*144], answers[m][k*144:(k+1)*144])
			}
			p.value("mix4", "NLL", task, m, seed, r.f("nll"), saved)
		}
		for _, m := range []string{"A", "B", "C", "D", "D_noKV", "D_uniform", "O", "L", "P", "final_mean"} {
			for j, group := range [][]string{tasks[:3], tasks[3:6], tasks[6:], tasks[9:]} {
				h := 0
				for _, t := range group {
					h += scores[t+"/"+m]
				}
				p.add("mix4", "正解率", []string{"1段階", "親の反復", "異種", "3種類すべて"}[j], m, seed, h, 144*len(group), rescored)
			}
		}
		totals := map[string]int{}
		sizes := map[string]int{}
		for _, r := range table("mix4/stress_"+seed, 132) {
			method := r["method"]
			a := r["alpha"]
			k := r["condition"] + "/" + method + "/" + a
			require(r["seed"] == seed && slices.Contains(tasks[6:], r["task"]), "bad stress row")
			r.eq("n", 144)
			if r["condition"] == "regular" && a == "1" {
				r.eq("correct", scores[r["task"]+"/"+method])
			}
			totals[k] += r.i("correct")
			sizes[k] += 144
		}
		for _, m := range []string{"A", "B", "C", "D"} {
			p.add("mix4", "正解率", "ID置換", m, seed, totals["rekey/"+m+"/1"], 864, saved)
			if m != "C" && m != "D" {
				continue
			}
			w := file[struct{ Weights [][]float64 }]("ja/mix4/" + m + "_" + seed + ".json").Weights
			for _, a := range strings.Fields("0 0.25 0.375 0.5 0.625 0.75 0.875 1") {
				k := "regular/" + m + "/" + a
				require(sizes[k] == 864, "missing %s", k)
				p.add("mix4", "混合比別", "α="+a, m, seed, totals[k], 864, saved)
				v := row{"a": a}.f("a")
				diag := 0.
				for j, x := range w {
					diag += x[j]
				}
				p.value("mix4", "担当比率 (%)", "α="+a, m, seed, 100*(1-v+v*diag)/3, rescored)
			}
		}
	}
}

type Predict func(exp, seed, mode string, facts [][]int, question []int) (int, error)

func (p *report) infer(predict Predict, exp, task, seed, mode string, rs []scene, reference []int) {
	if predict == nil {
		return
	}
	hits, same := 0, 0
	for j, s := range rs {
		y, e := predict(exp, seed, mode, s.Facts, s.Question)
		check(e)
		require(y >= 0 && y < len(labels), "invalid prediction")
		hits += bit(labels[y] == s.Answer)
		same += bit(y == reference[j])
	}
	p.add(exp, "Go 正解率", task, mode, seed, hits, len(rs), replayed)
	p.add(exp, "MLX との一致率", task, mode, seed, same, len(rs), replayed)
}

// HeldPair and Trace use the same split and last-update rule as evaluation.
func HeldPair(a, b int) bool                       { return held(a, b) }
func Trace(facts [][]int, q int, path []int) []int { return trace(facts, q, path) }
func KinVocabulary() ([]string, []string)          { return slices.Clone(labels), slices.Clone(rels) }
