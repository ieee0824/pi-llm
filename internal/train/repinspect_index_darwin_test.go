//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

//go:embed testdata/repindex.html
var riIndexPage []byte

// Reading guide. It consumes the checked aggregate CSV files, not the
// locally held training corpus, names, model outputs, or checkpoints.
type riMetric struct {
	Title, Table, Where, Base, Arms, Ratio string
	Small                                  bool
	Values                                 [][][2]int
}
type riChapter struct {
	Group, Title, Note, Path, Page string
	Stats                          []riMetric
}

func riCharts() []riChapter {
	metric := func(title, table, where, base, arms, ratio string, small bool) riMetric {
		return riMetric{title, table + ".csv", where, base, arms, ratio, small, nil}
	}
	return []riChapter{
		{"文章", "訓練に失敗例を足す", "同じ256本の書き出し。初めの失敗例を使い続ける条件と、学習途中で採り直す条件を比較。", "21-repetition-learning", "first-comparison", []riMetric{
			metric("48字以内に短い周期", "scores", "source=both", "", "Plain Fixed Refresh", "any/n", true),
		}},
		{"文章", "連続していない重複も教える", "4字の重複を罰する例と短周期の失敗例、新旧の重みで集めた例を比較。", "22-repeated-spans", "compare", []riMetric{
			metric("出力内で重複した4字", "scores", "doc=both", "", "Refresh Replay Span SpanReplay", "duplicates4/windows4", true),
			metric("48字以内に短い周期", "scores", "doc=both", "", "Refresh Replay Span SpanReplay", "events/n", true),
		}},
		{"文章", "同じ量を読むなら、新しい文章か", "追加で各6,291,456字。Againは前と同じ箇所、Newは別の箇所。次の文字を当てる試験と、自力で書く試験を分けて見る。", "22-more-prose", "compare", []riMetric{
			metric("原文の次の1字を正解", "test/scores", "doc=both", "", "Base Again New", "hits/labels", false),
			metric("48字以内に短い周期", "test/scores", "doc=both", "", "Base Again New", "events/n", true),
		}},
		{"文章", "128字書くと後半はどうなるか", "通常文だけを足したPlainと、失敗例を足した2条件。最後の48字に絞ると見落とす反復がある。", "22-long-repetition", "long", []riMetric{
			metric("最後の48字に短い周期", "windows", "source=both window=last", "", "Plain Fixed Refresh", "events/n", true),
			metric("128字のどこかに短い周期", "windows", "source=both window=full", "", "Plain Fixed Refresh", "events/n", true),
		}},
		{"文章", "「その時、」の次は「そ」か", "直前を指定した次字予測。「そ」が1位でも、続く4字まで同じになるとは限らない。", "22-repetition-continuations", "", []riMetric{
			metric("「その時、」を2回与えた直後に「そ」", "forced", "word=その時、 separator=both", "", "Base Plain Fixed Refresh", "top_two/n", true),
			metric("「ある日、その時、」の直後に「そ」", "forced", "word=その時、 separator=both", "", "Base Plain Fixed Refresh", "top_control/n", true),
		}},
		{"人物", "人物の教材を混ぜる", "人物の教材だけを足すRoleと、反復の負例も使うJoint。正解には二文字の数え方と句点も含む。", "22-context-reuse", "compare", []riMetric{
			metric("名前と句点が一致・A〜D", "answers", "cohort=main", "", "Role Joint", "exact/questions", false),
			metric("4問とも正解・A〜D", "answers", "cohort=main", "", "Role Joint", "all4/groups", false),
		}},
		{"人物", "名前に加えて、どこを読むか教える", "Writeは文字、Pointはその文字が本文中のどこにあるかも学ぶ。Eは人名が初見で、Fはさらに言い換えた条件。", "22-answer-position", "position", []riMetric{
			metric("4問とも正解・A〜D", "answers", "cohort=main", "", "Write Point", "all4/groups", false),
			metric("4問とも正解・E", "answers", "cohort=E", "", "Write Point", "all4/groups", false),
			metric("4問とも正解・F", "answers", "cohort=F", "", "Write Point", "all4/groups", false),
		}},
		{"人物", "初見の名前を本文から写す", "Copyは位置を教えたモデルに97個の係数を追加。Bothは前提と問いを一つずつ言い換えた教材も学ぶ。", "22-recombination", "recombination", []riMetric{
			metric("4問とも正解・初見名、基本の文型", "answers", "kind=U00 topic=all", "", "Point Copy Cross Both", "all4/scenes", false),
			metric("4問とも正解・初見名、両方を言い換え", "answers", "kind=U11 topic=all", "", "Point Copy Cross Both", "all4/scenes", false),
		}},
		{"人物", "間に入れる文の長さを分散する", "訓練に使った文字の種類と回数を合わせ、読点と「白い」を動かした。試験では未学習の14字と15字を挟む。", "22-gap-length", "gap", []riMetric{
			metric("4問とも正解・基本の文型", "tables/scores", "range=00@14-15", "", "NarrowCopy WideCopy", "all4/groups", false),
			metric("4問とも正解・両方を言い換え", "tables/scores", "range=11@14-15", "", "NarrowCopy WideCopy", "all4/groups", false),
		}},
		{"人物", "傘を返すのはどちらの人か", "初見名の貸し借り。二文とも手本に合ったか、人物と返却日を入れ替えた4通りが全部合ったか、普通の文章でも急に返し始めないか。", "22-return-story", "story", []riMetric{
			metric("二文とも一致・U", "stories", "kind=U", "", "Script Locate Relay", "exact/trials", false),
			metric("4通りすべて一致・U", "stories", "kind=U", "", "Script Locate Relay", "all4/scenes", false),
			metric("別の文章に「。その時、」を足すと教材の型が出た", "natural", "source=both", "", "New Calm Script Locate Relay", "leak/windows", true),
		}},
		{"生成方法", "書き出しだけを覚える", "新しい文章を追加したNew。Keyは入力だけを参照。Slideでは書くたびに出力も記憶に加える。", "22-prompt-cache", "cache", []riMetric{
			metric("64字以内に短い周期", "generations", "source=all", "New", "Raw Count Key Slide", "cycles/rows", true),
			metric("原文の次の1字を正解", "prediction", "source=all subset=all", "New", "Raw Count Key Slide", "hits/n", false),
		}},
		{"生成方法", "入力は思い出し、書いた文の反復は抑える", "ここからは反復対策を学習したCalm。Keyに出力の抑制を加えたMixで、必要な言葉まで消えないか。", "22-input-output-repeat", "output", []riMetric{
			metric("同じ12字以上が2か所", "generation", "source=all", "Calm", "Raw Key Soft Mix Old Gold", "repeat12/n", true),
			metric("同じ4字を再使用すべき位置で正解", "prediction", "source=all part=self4", "Calm", "Raw Key Soft Mix", "hits/n", false),
		}},
		{"生成方法", "同じ短い語を一度だけ許す", "Onceは2回目を許し、3回目以降や7字以上に延びる一致は抑える。Lateは長さだけを見る。", "22-short-reuse", "reuse", []riMetric{
			metric("同じ4字を再使用すべき位置で正解", "prediction", "source=all part=reuse", "Calm", "Key Mix Late Once", "hits/n", false),
			metric("128字のどこかに短い周期", "generation", "source=all", "Calm", "Key Mix Late Once Gold", "cycles/n", true),
			metric("同じ4字が3回目以降", "generation", "source=all", "Calm", "Key Mix Late Once Gold", "third4/windows", true),
		}},
		{"生成方法", "前に書いた位置までの距離を使う", "2回目の短い再使用を、Nearは16字以内、Farは17字以上の距離で許す。新たな書き出しで比べる。", "22-reuse-distance", "distance", []riMetric{
			metric("同じ4字を再使用すべき位置で正解", "prediction", "source=all part=reuse", "Calm", "Mix Once Near Far", "hits/n", false),
			metric("128字のどこかに短い周期", "generation", "source=all", "Calm", "Mix Once Near Far Gold", "cycles/n", true),
		}},
		{"生成方法", "次の1字に応じて参照の割合を変える", "新しい文章を追加したNew。Keyは毎回6%、Fitは最適な一定割合、Switchは7個の係数で毎回選ぶ。", "22-recall-weight", "memory-weight", []riMetric{
			metric("原文の次の1字を正解", "prediction", "source=all subset=all", "New", "Raw Key Fit Switch", "hits/n", false),
			metric("入力の記憶にない字で正解", "prediction", "source=all subset=unseen", "New", "Raw Key Fit Switch", "hits/n", false),
			metric("64字以内に短い周期", "generation", "source=all", "New", "Raw Key Fit Switch", "cycles/n", true),
			metric("出力内で重複した4字", "generation", "source=all", "New", "Raw Key Fit Switch", "dup4/windows", true),
			metric("書き出しと共通の4字", "generation", "source=all", "New", "Raw Key Fit Switch", "prompt4/windows", false),
		}},
	}
}

// Reject missing or ambiguous observations so a stale table can't silently
// turn into a zero. Trial totals are shown as counts, never averaged rates.
func (m *riMetric) collect(t *testing.T, dir string) {
	t.Helper()
	raw, e := os.ReadFile(dir + "/" + m.Table)
	if e != nil {
		t.Fatal(e)
	}
	records, e := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if e != nil || len(records) < 2 {
		t.Fatal(dir, m.Table, e)
	}
	ix := map[string]int{}
	for i, k := range records[0] {
		ix[k] = i
	}
	col := func(k string) int {
		v, ok := ix[k]
		if !ok {
			t.Fatal(dir, m.Table, "unknown field", k)
		}
		return v
	}
	filters := map[int]string{}
	for _, eq := range strings.Fields(m.Where) {
		k, v, _ := strings.Cut(eq, "=")
		filters[col(k)] = v
	}
	num, den, _ := strings.Cut(m.Ratio, "/")
	for _, arm := range strings.Fields(m.Arms) {
		var trials [][2]int
		base := arm
		if m.Base != "" {
			base = m.Base
			filters[col("mode")] = arm
		}
		for _, seed := range pgSeeds {
			filters[col("model")] = pgName(base, seed)
			var found int
		rows:
			for _, r := range records[1:] {
				for i, want := range filters {
					if r[i] != want {
						continue rows
					}
				}
				if found != 0 {
					t.Fatal(dir, m.Table, arm, seed, "duplicate observations")
				}
				a, e1 := strconv.Atoi(r[col(num)])
				n, e2 := strconv.Atoi(r[col(den)])
				if e1 != nil || e2 != nil || n <= 0 || a < 0 || n < a {
					t.Fatal(dir, m.Table, m.Ratio)
				}
				if len(m.Values) > 0 && m.Values[0][len(trials)][1] != n {
					t.Fatal(dir, m.Table, "incompatible denominators")
				}
				trials = append(trials, [2]int{a, n})
				found++
			}
			if found != 1 {
				t.Fatal(dir, m.Table, m.Where, arm, seed, "matches", found)
			}
		}
		m.Values = append(m.Values, trials)
	}
}

func TestRepetitionIndex(t *testing.T) {
	mode := os.Getenv("REP_INDEX")
	if mode == "" {
		t.Skip("REP_INDEX=all")
	}
	if mode != "preview" && mode != "all" {
		t.Fatal("REP_INDEX=all or preview")
	}
	t.Chdir("../..")
	var ready []riChapter
	for _, chapter := range riCharts() {
		dir := "experiments/2026-12-" + chapter.Path
		if mode == "preview" {
			if _, e := os.Stat(dir + "/" + chapter.Stats[0].Table); os.IsNotExist(e) {
				continue
			}
		}
		if _, e := os.Stat(dir + ".md"); e != nil {
			t.Fatal(e)
		}
		if chapter.Page != "" {
			if _, e := os.Stat(riRoot + chapter.Page + ".html"); e != nil {
				t.Fatal(e)
			}
		}
		for i := range chapter.Stats {
			chapter.Stats[i].collect(t, dir)
		}
		ready = append(ready, chapter)
	}
	if len(ready) == 0 {
		t.Fatal("empty report")
	}
	data, e := json.Marshal(struct {
		Trials   []int
		Chapters []riChapter
	}{pgSeeds[:], ready})
	mustWiki(e)
	if bytes.Contains(data, []byte("<")) || bytes.Count(riIndexPage, []byte("__RESULTS__")) != 1 {
		t.Fatal("data token")
	}
	page := bytes.Replace(riIndexPage, []byte("__RESULTS__"), data, 1)
	out := riRoot + "index"
	if mode == "preview" {
		out += "-preview"
	}
	mustWiki(os.WriteFile(out+".html", page, 0600))
	fmt.Println(out+".html", len(ready), "comparisons", len(page), "bytes")
}
