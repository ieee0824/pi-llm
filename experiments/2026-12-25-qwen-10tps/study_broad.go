//go:build qwenstudy

package main

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

func broadShard(i int) string { return fmt.Sprintf("broad-%03d", i) }
func broadPrompts() []string {
	var ps []string
	for _, pair := range [][2]string{
		{"a thread pool", "スレッドプール"}, {"a compiler", "コンパイラ"}, {"a database transaction", "データベースのトランザクション"}, {"a database index", "データベースのインデックス"},
		{"a linked list", "連結リスト"}, {"a binary tree", "二分木"}, {"a graph edge", "グラフの辺"}, {"an iterator", "イテレータ"},
		{"a memory page", "メモリページ"}, {"a pointer", "ポインタ"}, {"a CPU cache", "CPUキャッシュ"}, {"a memory allocator", "メモリ管理機構"},
		{"a network packet", "ネットワークパケット"}, {"a socket", "ソケット"}, {"a buffer", "バッファ"}, {"a timeout", "タイムアウト"},
		{"a regular expression", "正規表現"}, {"a floating point number", "浮動小数点数"}, {"a bit mask", "ビットマスク"}, {"an enumerated type", "列挙型"},
		{"a pure function", "純粋関数"}, {"a closure", "クロージャ"}, {"a unit test", "単体テスト"}, {"a race condition", "競合状態"},
		{"a command line argument", "コマンドライン引数"}, {"a character encoding", "文字コード"}, {"an environment variable", "環境変数"}, {"a file descriptor", "ファイル記述子"},
		{"a screen pixel", "画面のピクセル"}, {"a package manager", "パッケージマネージャー"}, {"a parser", "構文解析器"}, {"an event loop", "イベントループ"},
	} {
		for _, p := range []string{"What is %s?", "Describe %s in a few sentences for beginners.", "Give me a practical use for %s.", "How does %s work? Use a simple analogy."} {
			ps = append(ps, fmt.Sprintf(p, pair[0]))
		}
		for _, p := range []string{"%sとは何ですか？", "初めてプログラミングする人に%sを例を挙げて教えて。", "%sってどんなときに使うの？", "%sの仕組みを簡潔に説明してください。"} {
			ps = append(ps, fmt.Sprintf(p, pair[1]))
		}
	}
	for i, pair := range [][2]string{
		{"convert minutes into hours and minutes", "分を時間と分に直す"}, {"collapse consecutive spaces", "連続する空白を一つにまとめる"},
		{"select the last complete line of text", "最後の完全な行を取得する"}, {"check if a list is empty", "リストが空か確認する"},
		{"append a line number to each line of input", "入力の行末に行番号を付ける"}, {"escape quotation marks", "引用符をエスケープする"},
		{"compute a weighted sum of measurements", "測定値の重み付き和を求める"}, {"interleave two lists of strings", "二つの文字列リストを交互に並べる"},
		{"extract a file name extension", "ファイル名の拡張子を取り出す"}, {"print a table of squares", "平方数の表を出力する"},
		{"round a value to two decimal places", "小数点以下2桁に丸める"}, {"strip control characters", "制御文字を取り除く"},
		{"convert a hexadecimal color to RGB", "16進カラーコードをRGBに変換する"}, {"print each item on a new line", "要素を一つずつ改行して出力する"},
		{"compute the perimeter of a rectangle", "長方形の周の長さを求める"}, {"join a list of numbers with commas", "数字のリストをカンマで連結する"},
	} {
		for j, lang := range []string{"C", "Rust", "Python", "Go", "JavaScript", "Swift", "Java", "Ruby"} {
			en := []string{"Implement a %s function to %s.", "Use %s to %s and show one test.", "How can I %s? Use %s.", "Show a minimal %s example to %s. No explanation."}
			ja := []string{"%sで%sプログラムを作ってください。", "%sで%s関数を定義し、使用例も添えて。", "%sで%sには？", "%sで%sサンプルを短く書いて。"}
			k := (i + j) % 4
			if k == 2 {
				ps = append(ps, fmt.Sprintf(en[k], pair[0], lang))
			} else {
				ps = append(ps, fmt.Sprintf(en[k], lang, pair[0]))
			}
			ps = append(ps, fmt.Sprintf(ja[(i+3*j)%4], lang, pair[1]))
		}
	}
	if len(ps) != teacherBatch*8 {
		panic("unexpected broad set")
	}
	gen := rand.New(rand.NewPCG(712, 128))
	gen.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
	return ps
}
func broadStudy() {
	prompts := broadPrompts()
	taken := map[string]bool{}
	for _, g := range [][]string{teacherPrompts(), morePrompts(), prompts} {
		for _, p := range g {
			if taken[p] {
				panic("duplicate teacher prompt")
			}
			taken[p] = true
		}
	}
	for _, f := range []string{"/holdout.txt", "/holdout2.txt"} {
		for _, p := range strings.Split(strings.TrimSpace(string(read(studyDir+f))), "\n") {
			if taken[p] {
				panic("overlap")
			}
		}
	}
	fmt.Printf("teacher prompts total=%d no exact overlap with two test sets\n", len(taken))
	runTeacher(prompts, 128, broadShard)
}
