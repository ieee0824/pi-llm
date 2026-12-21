package train

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// X is the correct answer, Y the foil. Each pattern expresses the same
// relation twice with X mentioned first and twice with X mentioned last.
type railTask struct {
	name         string
	pairs, items string
	forms        [4]string
	cue          string
}

const people = "姉妹 兄弟 父母 兄妹 姉弟 父娘 母娘 兄姉 弟妹 父姉 母兄 父妹 母弟 妻夫 母姉 父弟"

var railTasks = []railTask{
	{"所有", people, "傘 財布 帽子 時計 手紙 弁当 鞄 包み 花束 写真 手帳 指輪 切符 鈴 箱 人形", [4]string{
		"YはXに一つしかないZを渡した。",
		"XはYから一つしかないZを受け取った。",
		"Yから一つしかないZを受け取ったのはXだった。",
		"Xに一つしかないZを渡したのはYだった。",
	}, "受け渡しが済んだ時点でZを持っていたのは"},
	{"移動", "村町 港島 山里 寺宿 谷丘 家駅 庭蔵 林川 城橋 岸船 森浜 店門 峠湖 池畑 海陸 沼滝", "", [4]string{
		"私はYを出発してXに着いた。",
		"私がXに着いたのはYを出た後だ。",
		"Yから出発した私が着いた先はXだった。",
		"私がXへ向かって出発した場所はYだった。",
	}, "この旅で私が向かった先は"},
	{"時間", people, "家に帰った 席に着いた 作業を始めた 村を出た 昼食をとった 門を通った 駅に着いた 風呂に入った 目を覚ました 川を渡った 宿を出た 朝食をとった 仕事を終えた 町に着いた 寝床に入った 部屋を出た", [4]string{
		"Yよりも前にXがZ。",
		"XがZ。その後にYも同じことをした。",
		"Yより先にZのはXだった。",
		"Xの方がYより先にZ。",
	}, "二人のうち先にZのは"},
	{"因果", "雨風 雪霧 波風 雷雨 霧風 風雪 雨雪 熱咳 咳熱 雪氷 雨雷 波霧 風雷 氷雪 霧雨 雪風",
		"祭りが中止になった 汽車が遅れた 船が引き返した 試合が中断した 飛行機が遅れた 屋根が壊れた 遠足が延期された 学校を休んだ 夜眠れなかった 道が通れなくなった 店を早く閉めた 船が出なかった 木が倒れた 車が止まった 山登りをやめた 橋が閉鎖された", [4]string{
			"ZのはYではなくXのせいだった。",
			"XのせいでZ。Yは関係なかった。",
			"Yは関係なく、XのせいでZ。",
			"ZのはXのせいで、Yのためではなかった。",
		}, "Z原因は"},
}

// A single neutral passage keeps the final 16 characters identical for
// every nonzero separation. Distances are lengths of the intervening text.
const railDiary = "この話は、古い日記に残っている。表紙には何も書かれていなかった。紙はもう、すっかり変色していた。私の前には古い日記が開いてある。小さな文字が、細かく並んでいる。行の終わりに丸い印がついていた。その時の様子を思い浮かべてみた。念のためにもう一度確かめてみた。"

type railPair struct {
	Task        string
	Scene, Form int
	Condition   string
	First       bool
	Prompt, End [2]string
}

func railPairs() []railPair {
	var rows []railPair
	diary := []rune(railDiary)
	for _, d := range railTasks {
		items := strings.Fields(d.items)
		for scene, pair := range strings.Fields(d.pairs) {
			names := []rune(pair)
			item := ""
			if len(items) != 0 {
				item = items[scene]
			}
			cue := strings.ReplaceAll(d.cue, "Z", item)
			for k, f := range d.forms {
				for _, cond := range []string{"gap0", "gap16", "gap64", "gap128", "recent", "tail", "one0", "one64"} {
					if k != 0 && (cond == "tail" || strings.HasPrefix(cond, "one")) {
						continue
					}
					row := railPair{Task: d.name, Scene: scene + 1, Form: k + 1, Condition: cond, First: strings.Index(f, "X") < strings.Index(f, "Y")}
					for side := range 2 {
						x, y := string(names[side]), string(names[1-side])
						row.End[side] = x + "だった。"
						fact := strings.NewReplacer("X", x, "Y", y, "Z", item).Replace(f)
						var prompt string
						switch cond {
						case "tail":
							prompt = string(diary[112:])
						case "one0":
							prompt = cue + row.End[side]
						case "one64":
							prompt = cue + row.End[side] + string(diary[64:])
						case "recent":
							prompt = railDiary + fact
						case "gap0":
							prompt = fact
						case "gap16":
							prompt = fact + string(diary[112:])
						case "gap64":
							prompt = fact + string(diary[64:])
						case "gap128":
							prompt = fact + railDiary
						}
						row.Prompt[side] = prompt + cue
					}
					rows = append(rows, row)
				}
			}
		}
	}
	return rows
}

func (r railPair) id() string {
	return fmt.Sprintf("%s-%02d-%d-%s", r.Task, r.Scene, r.Form, r.Condition)
}

func TestYamanotePairs(t *testing.T) {
	if n := utf8.RuneCountInString(railDiary); n != 128 {
		t.Fatalf("diary length %d", n)
	}
	rows := railPairs()
	if len(rows) != 4*16*23 {
		t.Fatal(len(rows))
	}
	seen := map[string]bool{}
	for _, r := range rows {
		a, b := []rune(r.Prompt[0]), []rune(r.Prompt[1])
		x, y := []rune(r.End[0])[0], []rune(r.End[1])[0]
		if seen[r.id()] || x == y || len(a) != len(b) || len(a)+5 > 256 {
			t.Fatal(r.id())
		}
		seen[r.id()] = true
		var diff []rune
		for i, v := range a {
			if v != b[i] {
				if !(v == x && b[i] == y || v == y && b[i] == x) {
					t.Fatal(r.id())
				}
				diff = append(diff, v)
			} else if v == x || v == y {
				t.Fatalf("extra cue %s %s", r.id(), r.Prompt[0])
			}
		}
		want := []rune{y, x}
		if r.First {
			want = []rune{x, y}
		}
		if r.Condition == "tail" {
			want = nil
		}
		if strings.HasPrefix(r.Condition, "one") {
			want = []rune{x}
		}
		if string(diff) != string(want) {
			t.Fatal(r.id(), string(diff), string(want))
		}
	}
}

type railScore struct {
	Bits    [2][2]float64 // NLL in bits, indexed by premise then ending
	Initial [2]float64    // log₂ P(first character A)/P(first character B)
	Rank    [2]int        // correct initial, excluding bytes and forbidden close quote
	Kept    [2]bool
}

// In each quartet exactly the same two facts are queried twice, once
// about the earlier mention and once about the later mention.
func railQuestions() []railPair {
	const gap = "思えば、ずいぶん昔のことである。今でも、あの日のことを思い出す。当時の様子は今もよく覚えている。ここでもう一つ確かめておきたい。"
	return railQuerySet("ask", gap, [][3]string{
		{"XがYにZを貸した。", "そのとき、Zを貸した人は", "そのとき、Zを借りた人は"},
		{"その日、私はXを離れ、ようやくYにたどり着いた。", "その日の出発地は", "その日の到着地は"},
		{"XがZ。次にYが同じことをした。", "先にZのは", "後にZのは"},
		{"ZのはXのせいだと考えられたが、調べるとYのせいだった。", "当初の予想によれば原因は", "調査の結果によれば原因は"},
	})
}

func railQuerySet(prefix, gap string, questions [][3]string) []railPair {
	var rows []railPair
	for j, d := range railTasks {
		items := strings.Fields(d.items)
		for scene, pair := range strings.Fields(d.pairs) {
			names := []rune(pair)
			item := ""
			if len(items) > 0 {
				item = items[scene]
			}
			for _, middle := range []string{"", gap} {
				for question := range 2 {
					r := railPair{Task: d.name, Scene: scene + 1, Form: question + 1, Condition: fmt.Sprintf("%s%d", prefix, utf8.RuneCountInString(middle)), First: question == 0}
					for i := range 2 {
						x, y := string(names[i^question]), string(names[1^i^question])
						repl := strings.NewReplacer("X", x, "Y", y, "Z", item)
						r.Prompt[i] = repl.Replace(questions[j][0] + middle + questions[j][question+1])
						r.End[i] = string(names[i]) + "だった。"
					}
					rows = append(rows, r)
				}
			}
		}
	}
	return rows
}

func TestYamanoteQuestions(t *testing.T) {
	rows := railQuestions()
	if len(rows) != 256 {
		t.Fatal(len(rows))
	}
	for i := 0; i < len(rows); i += 2 {
		a, b := rows[i], rows[i+1]
		if a.End != b.End || a.Condition != []string{"ask0", "ask64"}[i/2%2] {
			t.Fatal(a.id())
		}
		for side, p := range a.Prompt {
			other := b.Prompt[1-side]
			if len(p) != len(other) || p == other || p[:strings.LastIndex(p, "。")] != other[:strings.LastIndex(other, "。")] {
				t.Fatal(p, other)
			}
			first, second := []rune(a.End[side])[0], []rune(a.End[1-side])[0]
			if strings.Count(p, string(first)) != 1 || strings.Count(p, string(second)) != 1 || strings.IndexRune(p, first) > strings.IndexRune(p, second) {
				t.Fatal(p)
			}
		}
	}
}
