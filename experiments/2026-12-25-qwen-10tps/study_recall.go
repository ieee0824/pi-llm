//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
	"strings"
)

// Fresh prompts covering input/output, numerical routines and systems.
// Do not include them in any fit or use their teacher rows in a draft.
func extraPrompts() []string {
	var ps []string
	for _, topic := range [][2]string{
		{"a paper jam sensor", "紙詰まりセンサー"}, {"a trip odometer", "車のトリップメーター"},
		{"an automatic white balance setting", "カメラの自動ホワイトバランス"}, {"a mouse scroll wheel", "マウスのスクロールホイール"},
		{"a spreadsheet cell reference", "表計算のセル参照"}, {"a color palette", "画像のカラーパレット"},
		{"a priority inversion", "優先度の逆転"}, {"a display refresh rate", "画面のリフレッシュレート"},
		{"a watchdog timer", "ウォッチドッグタイマー"}, {"a transaction log", "トランザクションログ"},
		{"a read-only filesystem", "読み取り専用ファイルシステム"}, {"a byte order mark", "バイトオーダーマーク"},
		{"a stack frame", "スタックフレーム"}, {"a path separator", "ファイルパスの区切り文字"},
		{"a software build number", "ソフトウェアのビルド番号"}, {"a text editor's undo history", "エディターの取り消し履歴"},
	} {
		ps = append(ps, fmt.Sprintf("What does %s do? Illustrate it using a familiar example.", topic[0]), fmt.Sprintf("%sの役割を、初めて聞く人にもわかるように説明してください。", topic[1]))
	}
	for _, task := range [][2]string{
		{"count strings ending with a period", "末尾がピリオドの文字列を数える"},
		{"list all local minima of a sequence", "数列の極小値を列挙する"},
		{"convert degrees to radians", "角度を度からラジアンに変換する"},
		{"calculate the volume of a cone", "円錐の体積を求める"},
		{"interleave two arrays of different lengths", "長さが異なる2配列の要素を交互に並べる"},
		{"return the sum of the first and last digits", "十進数の最初と最後の桁の和を返す"},
		{"build a histogram of ASCII letters", "ASCIIの英字の頻度を集計する"},
		{"capitalize words longer than three letters", "4文字以上の英単語の先頭を大文字にする"},
	} {
		for _, lang := range []string{"Java", "Python"} {
			ps = append(ps, fmt.Sprintf("In %s, implement a function to %s. Write one test, too.", lang, task[0]), fmt.Sprintf("%sで%s関数を作成し、使用例を一つ示して。", lang, task[1]))
		}
	}
	if len(ps) != 64 {
		panic("holdout size")
	}
	seen := map[string]bool{}
	for _, g := range [][]string{teacherPrompts(), morePrompts(), broadPrompts(), routePrompts(), ps} {
		for _, s := range g {
			if seen[s] {
				panic("prompt overlap")
			}
			seen[s] = true
		}
	}
	for _, name := range []string{"holdout", "holdout2", "holdout3"} {
		tests := strings.Split(strings.TrimSpace(string(read(studyDir+"/"+name+".txt"))), "\n")
		if len(tests) != 4 {
			panic("four prompts required")
		}
		for _, s := range tests {
			if seen[s] {
				panic("Pi prompt overlap")
			}
			seen[s] = true
		}
	}
	fmt.Printf("unique=%d fresh_64_sha256=%x\n", len(seen), sha256.Sum256([]byte(strings.Join(ps, "\n")+"\n")))
	return ps
}
func recallStudy() {
	riskMode = true
	cmds := os.Args[2:]
	if len(cmds) != 1 {
		panic("recall data | dev | confirm")
	}
	if cmds[0] == "data" {
		runTeacher(extraPrompts(), 128, func(int) string { return "recall-test" })
		return
	}
	ids := frozenGate()
	f := frozenMargin()
	all := func(v []float32) float32 { return min(f(v), 0) }
	emb := model()[q.Emb]
	tab := buildLanes(emb, ids, studyDir+"/assets/basis128.bin")
	tab.queryTransform(studyDir + "/assets/query128.bin")
	switch cmds[0] {
	case "confirm":
		var set []sample
		load("recall-test", &set)
		if len(set) != 64 {
			panic("holdout")
		}
		prompts := extraPrompts()
		tok := tokenizer()
		for i, r := range set {
			if !slices.Equal(tok.Prompt(prompts[i]), r.IDs[:len(r.IDs)-r.Tail]) {
				panic("misaligned holdout")
			}
		}
		for i, g := range [][]sample{set[:32], set[32:], set} {
			tag := []string{"prose", "code", "both"}[i]
			tab.report(emb, ids, f, g, "search_"+tag)
			tab.report(emb, ids, all, g, "recall_"+tag)
		}
	case "dev":
		for i, g := range auditGroups() {
			tab.report(emb, ids, all, g, []string{"pair", "prior", "long512", "valid", "broad6", "source", "extended67"}[i])
		}
	default:
		panic("bad argument")
	}
}
