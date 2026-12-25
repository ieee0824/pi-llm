//go:build qwenstudy

package main

import (
	"fmt"
	"math/rand/v2"
)

// Longer independent coding tasks. The shuffled last batch is reserved.
func morePrompts() []string {
	var ps []string
	tasks := [][2]string{
		{"merge sorted integer ranges", "整数区間をマージする"},
		{"parse a log line into named fields", "ログをフィールドに分解する"},
		{"serialize an inventory item to JSON", "在庫をJSONで表す"},
		{"order records by timestamp", "時刻順でデータを整列する"},
		{"compute a moving median", "移動中央値を計算する"},
		{"implement a circular buffer", "リングバッファを実装する"},
		{"paginate records safely", "一覧をページごとに区切る"},
		{"normalize a relative file name", "相対パスを正規化する"},
		{"sum each column of a matrix", "行列の列ごとの合計を求める"},
		{"find a cycle in a directed graph", "有向グラフに閉路があるか判定する"},
		{"deduplicate entries while retaining their order", "順序を保ったまま重複を除去する"},
		{"maintain a list of scheduled events", "イベントの実行予定を管理する"},
		{"format elapsed time in milliseconds", "経過時間をミリ秒で表示する"},
		{"split text into lines with both CRLF and LF", "CRLFとLFの両方に対応して改行で分割する"},
		{"apply a discount to an invoice", "請求額を割引する"},
		{"parse a comma-separated list of integers", "カンマ区切りの整数列を読み込む"},
		{"write a priority queue for tasks", "タスクの優先度付きキューを作る"},
		{"add and remove a contact by name", "名前で連絡先を登録したり削除したりする"},
		{"compute the edit distance between two words", "二つの単語の編集距離を求める"},
		{"wrap a string at word boundaries", "単語の境界でテキストを折り返す"},
		{"implement a sparse vector and its dot product", "疎ベクトルの内積を計算する"},
		{"filter a table by multiple conditions", "表を複数の条件で絞り込む"},
		{"build a binary min heap", "最小ヒープを作る"},
		{"iterate over a grid and its neighbors", "格子と隣接マスを走査する"},
		{"simulate a pair of dice", "サイコロを二つ振る処理を模擬する"},
		{"measure the area of a polygon", "多角形の面積を計算する"},
		{"look up values by a prefix in a trie", "トライ木で前方一致検索をする"},
		{"read a file with explicit error handling", "エラーを処理しながらファイルを読み込む"},
		{"implement an undo stack", "取消履歴をスタックに保存する"},
		{"sort strings by their character counts", "文字数順で文字列を並べ替える"},
		{"join two tables on a numeric id", "数値のIDで二つのテーブルを結合する"},
		{"compare two sets of labels", "ラベルの集合を二つ比較する"},
	}
	for _, lang := range []string{"Go", "C", "Python", "JavaScript", "C++", "Rust", "Java", "TypeScript"} {
		for i, t := range tasks {
			en := []string{"In %s, %s. Show two test cases.", "Write %s code to %s. Return code only.", "Please demonstrate how to use %s to %s.", "%s example to %s, with comments."}
			ja := []string{"%sで%sサンプルを作って。", "%sで%sにはどう書くの？", "%sを使って%s方法をコードと一緒に教えて。", "%sで%s関数とテストを書いてください。"}
			ps = append(ps, fmt.Sprintf(en[i%4], lang, t[0]), fmt.Sprintf(ja[(i+i/4)%4], lang, t[1]))
		}
		for _, what := range []string{"a missing boundary check", "an invalid index", "an empty input", "a missing return value", "incorrect rounding", "a shadowed variable", "an uninitialized counter", "a memory leak"} {
			ps = append(ps, "Show a short example of "+what+" in "+lang+" and rewrite the corrected function.")
		}
	}
	if len(ps) != 9*teacherBatch {
		panic("unexpected size")
	}
	g := rand.New(rand.NewPCG(44, 192))
	g.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] })
	return ps
}
func extendedShard(i int) string { return fmt.Sprintf("extended-%03d", i) }
