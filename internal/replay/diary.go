package replay

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Generate func(string) (string, error)

func diaryPrompt(text, mode string, order []int) string {
	x := []rune(text)
	if mode == "swap" {
		return string(x[6:12]) + string(x[:6]) + string(x[12:])
	}
	if strings.HasSuffix(mode, "reverse") {
		order = []int{3, 2, 1, 0}
	} else if !strings.HasSuffix(mode, "random") {
		return text
	}
	parts := strings.Split(string(x[12:27]), "、")
	return string(x[:12]) + strings.Join([]string{parts[order[0]], parts[order[1]], parts[order[2]], parts[order[3]]}, "、") + string(x[27:])
}
func diaryGold(prompt string) string {
	x := []rune(prompt)
	require(len(x) == 40, "invalid prompt")
	who := map[rune]rune{x[0]: x[4], x[6]: x[10]}[x[28]]
	index := func(lex string, c rune) int {
		v := slices.Index([]rune(lex), c)
		require(v >= 0, "unknown symbol %c", c)
		return v
	}
	const times = "朝昼夕夜"
	t := index(times, x[35]) + 2*bit(x[37] == '次') - 1
	require(t >= 0 && t < 4, "invalid time")
	when := []rune(times)[t]
	var place rune
	for j := 12; j < 28; j += 4 {
		if x[j] == when {
			place = x[j+2]
		}
	}
	require((index("凛澪杏結葵楓", who)+t+index("森海山庭家浜", place))%6 == 0, "unexpected split")
	act := map[rune]string{'森': "鳥を眺め", '海': "貝を集め", '山': "星を見", '庭': "花を植え", '家': "本を調べ", '浜': "砂を固め"}[place]
	end := "る。"
	if x[32] == '日' {
		end = "た。"
	}
	return string(when) + "、" + string(who) + "は" + string(place) + "で" + act + end
}
func (p *report) diary(generate Generate) {
	rows := lines[map[string]string]("ja/phrase/generated_41.jsonl")
	require(len(rows) == 960, "expected 960 prompts")
	syntax := regexp.MustCompile(`^[朝昼夕夜]、[凛澪杏結葵楓]は[森海山庭家浜]で(鳥を眺め|貝を集め|星を見|花を植え|本を調べ|砂を固め)[たる]。$`)
	counts := map[string][6]int{}
	seen := map[string]bool{}
	answers := map[string]bool{}
	rng := seeded(8003)
	for i, r := range rows {
		gold, text := r["answer"], r["prompt"]
		require(!seen[text] && diaryGold(text) == gold, "bad diary question %d", i)
		seen[text] = true
		answers[gold] = true
		order := rng.sample([]int{0, 1, 2, 3}, 4)
		for mode, y := range r {
			if mode == "answer" || mode == "prompt" {
				continue
			}
			input := diaryPrompt(text, mode, order)
			if generate != nil && strings.HasPrefix(mode, "time_shift") {
				v, e := generate(input)
				check(e)
				require(v == y, "%s/%d: Go %q vs MLX %q", mode, i, v, y)
			}
			v := counts[mode]
			v[0] += bit(y == gold)
			v[1] += bit(syntax.MatchString(y))
			a, b := []rune(y), []rune(gold)
			for j, k := range []int{0, 2, 4} {
				v[j+2] += bit(len(a) > k && a[k] == b[k])
			}
			v[5] += bit(len(a) >= 6 && string(a[6:]) == string(b[6:]))
			counts[mode] = v
			p.example(sample{"phrase", "960問", mode, "41", input, gold, y})
		}
	}
	require(len(answers) == 48 && len(counts) == 21, "unexpected diary variants %d/%d", len(answers), len(counts))
	// Compare the recalculated fields with the historical table, never use it as input.
	verified := 0
	for _, line := range strings.Split(string(read("ja/phrase/summary.md")), "\n") {
		cols := strings.Split(line, "|")
		if len(cols) != 9 {
			continue
		}
		mode := cols[1]
		v, ok := counts[mode]
		if !ok {
			continue
		}
		src := rescored
		if generate != nil && strings.HasPrefix(mode, "time_shift") {
			src = replayed
		}
		for i, k := range []string{"全文", "文型", "時刻", "人物", "場所", "動作と語尾"} {
			require(strconv.Itoa(v[i]) == cols[i+2], "phrase %s %s: %d vs %s", mode, k, v[i], cols[i+2])
			p.add("phrase", k, "960問", mode, "41", v[i], 960, src)
		}
		verified++
	}
	require(verified == len(counts), "incomplete diary baseline")
}
