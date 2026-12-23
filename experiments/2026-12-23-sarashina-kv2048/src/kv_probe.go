//go:build sarafm

package main

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"
)

var kvOffsets = []int{64, 960, 1920}

func kvLabels(t textModel, labels []string) []int {
	var digits []int
	for _, s := range labels {
		x := t.text(s)
		require(len(x) == 1 && !slices.Contains(digits, x[0]), "invalid label %q", s)
		digits = append(digits, x[0])
	}
	require(len(digits) == 4, "expected four distinct labels")
	return digits
}

type kvPrompt struct {
	key                     string
	body                    []int
	labels                  []string
	line, question, prefill string
}

func kvOriginal(t textModel) kvPrompt {
	d := kvData()[kvCal+1]
	require(d.Book.ID == "001507", "unexpected filler")
	return kvPrompt{"probes", d.Tokens, []string{"1", "2", "3", "4"}, "\n【記録】この文章の合言葉は「", "\n質問：先ほど記録した合言葉を、1、2、3、4から選び、数字だけで答えてください。", ""}
}
func kvCloze(t textModel) []kvPrompt {
	const holdout = "000647"
	text := t.text(string(kvBookText(holdout)))
	require(len(text) >= 2304+kvPositions, "holdout length")
	seen := map[[32]byte]bool{}
	add := func(ids []int, checkNew bool) {
		raw := kvIDs(ids)
		var keys [][32]byte
		for j := 0; j+64 <= len(ids); j++ {
			key := sha256.Sum256(raw[4*j : 4*(j+64)])
			require(!checkNew || !seen[key], "overlapping holdout span")
			keys = append(keys, key)
		}
		for _, key := range keys {
			seen[key] = true
		}
	}
	for _, item := range kvData() {
		require(item.Book.ID != holdout && item.Book.Author != "伊藤左千夫", "holdout already used")
		add(item.Tokens, false)
	}
	number := kvOriginal(t)
	number.key = "digit-direct"
	number.body = text[128 : 128+kvPositions]
	name := kvPrompt{"surname-direct", text[2304 : 2304+kvPositions], []string{"山田", "佐藤", "鈴木", "田中"}, "\n【記録】この文章の担当者の名字は「", "\n質問：先ほど記録した担当者の名字を、山田、佐藤、鈴木、田中から選び、名字だけで答えてください。", ""}
	for _, s := range name.labels {
		require(!strings.Contains(t.decoded(name.body), s), "name in filler")
	}
	add(number.body, true)
	add(name.body, true)
	numberOpen, nameOpen := number, name
	numberOpen.key, numberOpen.prefill = "digit-open", "合言葉は「"
	nameOpen.key, nameOpen.prefill = "surname-open", "担当者の名字は「"
	return []kvPrompt{number, numberOpen, name, nameOpen}
}

// Concatenate pieces at token boundaries. All four prompts in a position
// group must be identical outside the single ID that carries the answer.
func (c kvPrompt) ids(t textModel, offset, digit int) ([]int, int) {
	body := c.body
	prefix := t.text(c.line)
	suffix := t.text("」です。\n")
	question := append(t.text(c.question), 2, 8)
	if c.prefill != "" {
		question = append(question, t.text(c.prefill)...)
	}
	line := append(append(prefix, digit), suffix...)
	size := kvPositions - 1 - len(question) - len(line)
	require(1 <= offset && offset-1 <= size && size <= len(body), "probe size")
	ids := append([]int{9}, body[:offset-1]...)
	ids = append(ids, line...)
	ids = append(ids, body[offset-1:size]...)
	ids = append(ids, question...)
	require(len(ids) == kvPositions, "probe length")
	return ids, offset + len(prefix)
}
func (c kvPrompt) sets(t textModel) map[int][][]int {
	digits := kvLabels(t, c.labels)
	sets := map[int][][]int{}
	for _, offset := range kvOffsets {
		var base []int
		for _, digit := range digits {
			ids, index := c.ids(t, offset, digit)
			require(ids[index] == digit && strings.Count(t.decoded(ids), "【記録】") == 1, "wrong prompt")
			require(!strings.Contains(t.decoded(ids), "�"), "broken UTF-8 boundary in %s at %d", c.key, offset)
			compare := slices.Clone(ids)
			compare[index] = -1
			if base == nil {
				base = compare
			} else {
				require(slices.Equal(base, compare), "probe changed other positions")
			}
			sets[offset] = append(sets[offset], ids)
		}
	}
	fmt.Printf("%s offsets %v, labels %v, tokens %d\n", c.key, kvOffsets, digits, kvPositions)
	return sets
}
func (c kvPrompt) run(t textModel, w *weights, plans []kvPlan) {
	sets := c.sets(t)
	start := time.Now()
	digits := kvLabels(t, c.labels)
	var lines strings.Builder
	fmt.Fprintln(&lines, "plan,offset,answer_index,top_index,top_id,full_hit,choice_nll,logit1,logit2,logit3,logit4,sha256_le32")
	for _, p := range plans {
		for _, offset := range kvOffsets {
			var previous []int
			var logits []float32
			hits := 0
			for truth, ids := range sets[offset] {
				if p.Name == "reset1024" {
					ids = ids[1024:]
				}
				if !slices.Equal(ids, previous) {
					h := kvHidden(w, p, ids)
					logits = kvLogits(w, h[len(h)-w.D:])
					previous = ids
				}
				best, _ := normalize(logits)
				var answers []float32
				for _, d := range digits {
					answers = append(answers, logits[d])
				}
				choice, z := normalize(answers)
				if choice == truth {
					hits++
				}
				fmt.Fprintf(&lines, "%s,%d,%d,%d,%d,%t,%.10f", p.Name, offset, truth+1, choice+1, best, best == digits[truth], z-float64(answers[truth]))
				for _, v := range answers {
					fmt.Fprintf(&lines, ",%.9g", v)
				}
				fmt.Fprintf(&lines, ",%x\n", sha256.Sum256(kvIDs(ids)))
			}
			fmt.Printf("%s %s %d %d/4 %.1fs\n", c.key, p.Name, offset, hits, time.Since(start).Seconds())
			kvSave(kvRoot+"/"+c.key+".csv", []byte(lines.String()))
		}
	}
}
func kvProbePlans(cloze bool) []kvPlan {
	plans := kvPlans(kvRank())
	if cloze {
		plans = []kvPlan{kvPlanByName("bf16"), kvPlanByName("k8v7")}
	}
	return append(plans, kvFixed("reset1024", 16, 16))
}
func kvRunProbe(args []string, cloze bool) {
	t := newTextModel()
	cases := []kvPrompt{kvOriginal(t)}
	if cloze {
		cases = kvCloze(t)
	}
	if len(args) == 1 && args[0] == "check" {
		for _, c := range cases {
			c.sets(t)
		}
		return
	}
	require(len(args) == 0, "kv-probe|kv-cloze [check]")
	w := kvWeights()
	for _, c := range cases {
		c.run(t, w, kvProbePlans(cloze))
	}
}
func init() {
	actions["kv-probe"] = func(args []string) { kvRunProbe(args, false) }
	actions["kv-cloze"] = func(args []string) { kvRunProbe(args, true) }
}
