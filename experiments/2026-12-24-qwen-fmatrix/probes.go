//go:build qwf

package main

import "strings"

// Locked before the first pruning run. These are reference continuations,
// not a claim that each is the only acceptable answer.
var fresh = []example{
	{"C言語でintの下位8ビットを取り出して返す関数を書いて。", "unsigned low8(int x) {\n    return (unsigned)x & 255u;\n}"},
	{"Rustでスライスの末尾をOptionで受け取る式を1つ。変数名はitems。", "items.last()"},
	{"Goで名前付きのチャネルchを閉じるには？", "close(ch)"},
	{"JavaScriptで文字列sを小文字にしてから空白を除去する。前後の空白のみ。", "s.toLowerCase().trim()"},
	{"SQLでeventsテーブルのkindごとに件数を集計してください。", "SELECT kind, COUNT(*) FROM events GROUP BY kind;"},
	{"How do you release memory obtained from malloc in C? Use ptr.", "free(ptr);"},
	{"Write a Go function to append a byte b to a byte slice s.", "func push(s []byte, b byte) []byte {\n    return append(s, b)\n}"},
	{"Give a Rust expression to turn a &str named word into an owned String.", "word.to_owned()"},
	{"Write a line of JavaScript to convert an array called nums into a comma-separated string.", "nums.join(',')"},
	{"In x86 NASM syntax, clear EDX using XOR. Return one instruction.", "xor edx, edx"},
	{"次の命令を順に実行した後のeaxの値は何ですか。\nmov eax, 3\nshl eax, 2", "12"},
	{"What does the C expression (17 % 5) evaluate to?", "2"},
	{"Goのlen([]int{9, 4, 6, 3})の結果を数値だけで答えて。", "4"},
	{"2進数の10101010を16進数で表すと？", "0xAA"},
	{"二分探索の前提を1文で教えてください。", "探索する配列が順序に従って整列されている必要があります。"},
	{"Explain why copying a pointer is different from copying the pointed-to object.", "A copied pointer refers to the same object, whereas a copied object has its own storage."},
	{"Why is a newline useful at the end of a text file?", "It terminates the last line so that line-oriented tools can read it consistently."},
	{"What does a compiler do? Answer in one sentence.", "A compiler translates source code into another representation, such as machine code."},
	{"浮動小数点で0.1を厳密に表せない理由を短く。", "0.1は2進数では無限に続く小数になるためです。"},
	{"「今日は風が強いです」を英語にしてください。", "It is windy today."},
	{"Translate 'The key is under the blue cup.' into Japanese.", "鍵は青いカップの下にあります。"},
	{"美咲は青い箱を直樹に渡した。直樹はその箱を棚に置いた。箱はいまどこ？", "棚の上です。"},
	{"A train leaves at 09:35 and takes 50 minutes. When does it arrive?", "10:25"},
	{"鉛筆が18本あります。3人で同じ本数ずつ分けました。1人分の本数は？", "6本です。"},
}
var freePrompts = []string{
	"C言語で2個のunsignedを比較し、小さい方を返す関数を出力。コードだけ。",
	"Give the exact output of this JavaScript expression, with no explanation.\n[3, 8, 1].map(x => x + 1).join('-')",
	"Goでintのスライスの最後の要素を返す関数を1つ書いてください。空のときは0を返す。",
	"Write x86 NASM instructions to return 9 from a function using EAX. Only code.",
	"Explain in one sentence how a ring buffer wraps around.",
	"冬に水を外に置いておくと凍るのはなぜですか。小学生向けに1文で。",
	"赤い本は太郎が持っていた。その本を太郎は春香に渡した。いま本を持っているのは誰？ 名前だけで答えて。",
	"Write a short SQLite query that lists the distinct cities in a table named users.",
}

func questionLists() ([]example, []example) {
	cal := append(append([]example{}, calibrate...), moreCode...)
	dev := append(append(append([]example{}, choose...), confirm...), recheck...)
	seen := map[string]bool{}
	add := func(text string) {
		key := strings.ToLower(strings.Join(strings.Fields(text), ""))
		must(key != "" && !seen[key], "duplicate prompt "+text)
		seen[key] = true
	}
	for _, set := range [][]example{cal, dev, fresh, freshScale, freshControl} {
		for _, p := range set {
			add(p.Question)
		}
	}
	for _, s := range append(append([]string{}, freePrompts...), freeScale...) {
		add(s)
	}
	for _, s := range freeControl {
		add(s)
	}
	must(len(freshControl) == 16 && len(freeControl) == 8 && len(cal) == 32 && len(dev) == 28 && len(fresh) == 24 && len(freePrompts) == 8 && len(freshScale) == 24 && len(freeScale) == 8, "prompt count")
	return cal, dev
}
