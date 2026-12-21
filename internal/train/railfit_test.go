package train

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

const fitRoot = "build/yamanote-fit/"
const fitSteps = 2048

func fitTransfer() []railPair {
	const gap = "あの日のことを順に話してみよう。あたりはもうすっかり静かだった。どこからか人の声が聞こえていた。ここで一つ大事なことを思い出す。"
	return railQuerySet("new", gap, [][3]string{
		{"Xは自分のZをYにあげた。", "Zをあげたのは", "Zをもらったのは"},
		{"Xから旅を始めた私は、ついにYに着いた。", "旅が始まった場所は", "旅が終わった場所は"},
		{"XがZのは、Yより早かった。", "早い方は", "遅い方は"},
		{"ZのはXが理由だという説は誤りで、真相はYのせいだった。", "間違っていた説が挙げた理由は", "本当の理由は"},
	})
}

// Reuse the previous templates but exclude every held-out pair in both
// orders. Both members of a pair are presented within the same update.
func fitExamples() []railPair {
	rng := rand.New(rand.NewPCG(42, 20261221))
	inserts := []string{"当時の記録をゆっくり調べてみた。", "そこには次のように記されている。", "そこにいた全員が顔を見合わせた。", "それから、話の続きを思い出した。", "その話を聞いて、私は少し考えた。", "少し前の話に戻ることにしよう。", "この出来事を忘れるはずもない。", "話はまだこれで終わりではない。"}
	pools := []string{"姉妹兄弟父母娘夫妻孫嫁婿", "村町港島山里寺宿谷丘家駅庭蔵林川城橋岸船森浜店門峠湖池畑海陸沼滝", "姉妹兄弟父母娘夫妻孫嫁婿", "雨風雪霧波雷氷嵐雲霜"}
	bases := append(railPairs(), railQuestions()...)
	var out []railPair
	used := map[string]bool{}
	for j, task := range railTasks {
		var forms []railPair
		for _, r := range bases {
			if r.Task == task.name && (r.Condition == "gap0" || r.Condition == "ask0") {
				forms = append(forms, r)
			}
		}
		forbidden := map[string]bool{}
		for _, p := range strings.Fields(task.pairs) {
			forbidden[p] = true
			forbidden[string([]rune{[]rune(p)[1], []rune(p)[0]})] = true
		}
		for k := 0; k < fitSteps/8; k++ {
			// Half regular, half inverse-query pairs. Draw concrete nouns anew.
			form := k % 8
			if form >= 4 {
				form = 4 + (form % 2)
			}
			var options []railPair
			for _, r := range forms {
				idx := r.Form - 1
				if r.Condition == "ask0" {
					idx += 4
				}
				if idx == form {
					options = append(options, r)
				}
			}
			for attempt := 0; ; attempt++ {
				if attempt > 10000 {
					panic("exhausted relationship examples")
				}
				r := options[rng.IntN(len(options))]
				pool := []rune(pools[j])
				if j == 3 && (r.Scene == 8 || r.Scene == 9) {
					pool = []rune("熱咳傷病")
				}
				a, b := pool[rng.IntN(len(pool))], pool[rng.IntN(len(pool))]
				if a == b || forbidden[string([]rune{a, b})] {
					continue
				}
				repl := strings.NewReplacer(string([]rune(r.End[0])[0]), string(a), string([]rune(r.End[1])[0]), string(b))
				var gap string
				for _, idx := range rng.Perm(len(inserts))[:rng.IntN(5)] {
					gap += inserts[idx]
				}
				valid := true
				for i, p := range r.Prompt {
					cut := strings.LastIndex(p, "。") + len("。")
					s := repl.Replace(p[:cut]) + gap + repl.Replace(p[cut:])
					if strings.Count(s, string(a)) != 1 || strings.Count(s, string(b)) != 1 || used[s] || utf8.RuneCountInString(s) > 124 {
						valid = false
						break
					}
					r.Prompt[i] = s
					r.End[i] = repl.Replace(r.End[i])
				}
				if valid {
					r.Condition = strings.TrimSuffix(r.Condition, "0") + fmt.Sprint(utf8.RuneCountInString(gap))
					used[r.Prompt[0]] = true
					used[r.Prompt[1]] = true
					out = append(out, r)
					break
				}
			}
		}
	}
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func TestRailFitSplit(t *testing.T) {
	train := fitExamples()
	test := append(append(railPairs(), railQuestions()...), fitTransfer()...)
	held := map[string]bool{}
	pairKey := func(r railPair) string {
		a, b := []rune(r.End[0])[0], []rune(r.End[1])[0]
		return fmt.Sprintf("%c%c", min(a, b), max(a, b))
	}
	for _, r := range test {
		held[pairKey(r)] = true
	}
	counts := map[string]int{}
	synthetic := 0
	for _, r := range train {
		for i, p := range r.Prompt {
			synthetic += utf8.RuneCountInString(p+r.End[i]) - 1
		}
		if held[pairKey(r)] {
			t.Fatal("leak", r)
		}
		counts[r.Task]++
	}
	for _, d := range railTasks {
		if counts[d.name] != fitSteps/8 {
			t.Fatal(counts)
		}
	}
	t.Logf("synthetic predictions %d/%d", synthetic, fitSteps*256)
	if len(fitTransfer()) != 256 || fitTransfer()[2].Condition != "new64" {
		t.Fatal("new split")
	}
}

// Old controls, unseen forms, then a deliberately in-sample diagnostic.
func fitProbes() []railPair {
	rows := fitTransfer()
	for _, r := range railPairs() {
		if r.Condition == "gap64" {
			rows = append(rows, r)
		}
	}
	for _, r := range railQuestions() {
		if r.Condition == "ask64" {
			rows = append(rows, r)
		}
	}
	n := map[string]int{}
	for _, r := range fitExamples() {
		if n[r.Task] >= 8 {
			continue
		}
		n[r.Task]++
		r.Condition = "seen"
		r.Scene = n[r.Task]
		rows = append(rows, r)
	}
	return rows
}

func TestRailFitProbes(t *testing.T) {
	id := map[string]bool{}
	origin := map[string]bool{}
	for _, r := range fitExamples() {
		for _, p := range r.Prompt {
			if origin[p] {
				t.Fatal("duplicate train", p)
			}
			origin[p] = true
		}
	}
	for _, r := range fitProbes() {
		if id[r.id()] {
			t.Fatal("duplicate id", r.id())
		}
		id[r.id()] = true
		for i, p := range r.Prompt {
			x, y := string([]rune(r.End[i])[0]), string([]rune(r.End[1-i])[0])
			if origin[p] != (r.Condition == "seen") || strings.Count(p, x) != 1 || strings.Count(p, y) != 1 || (strings.Index(p, x) < strings.Index(p, y)) != r.First {
				t.Fatal(r)
			}
		}
	}
	if len(id) != 672 {
		t.Fatal(len(id))
	}
}
