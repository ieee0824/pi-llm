//go:build qwf

package main

import (
	"crypto/sha256"
	"fmt"
)

const controlSHA = "4d43bae00e4c9aef85babe55cbb59286e2f59a6601d259acbdfa6e2608265b7e"

func packControl() {
	b, _ := roundScales(original(), precision{7, 0}, nil)
	must(fmt.Sprintf("%x", sha256.Sum256(b)) == controlSHA, "not the original s7 control")
	compressFile(b, "literal-s7", literal4, true)
}
func testControl() {
	questionLists()
	var file archiveResult
	readStudy("literal-s7", &file)
	must(file.ModelSHA == controlSHA, "wrong control model")
	d := decision{Dev: trial{Name: "s7-p00", ModelSHA: controlSHA}, File: file}
	heldout("s7", d, freshControl, freeControl)
}

// Disjoint supplemental check of the pre-existing seven-bit control.
var freshControl = []example{
	{"Write a single C statement that sets the first byte of buffer buf to zero.", "buf[0] = 0;"},
	{"Cのポインタ演算で、int *p を1個進めるにはどう書く？", "p++;"},
	{"Goでxが文字列かどうか型アサーションで安全に調べたい。", "s, ok := x.(string)"},
	{"Write a Go expression for the capacity of a channel named jobs.", "cap(jobs)"},
	{"Give a Rust expression to convert a bool named ok to u8.", "u8::from(ok)"},
	{"Rustの文字列sから空白を両端だけ削りたい。", "s.trim()"},
	{"SQLでscores表からpointsが80以上の人のnameを取り出す。", "SELECT name FROM scores WHERE points >= 80;"},
	{"Create an empty Set in JavaScript named tags.", "const tags = new Set();"},
	{"What does the x86 instruction inc eax do?", "It adds one to the value in EAX."},
	{"mov edx, 5 と imul edx, edx, 3 の実行後にEDXには何が入る？", "15"},
	{"ファイル名の拡張子を変えれば画像の形式も変わりますか？", "いいえ。拡張子を変えてもファイルの内容は変わりません。"},
	{"Why can two processes have the same virtual address for different data?", "Each process has its own virtual address space."},
	{"「窓を開けてもいいですか」を英訳してください。", "May I open the window?"},
	{"Which is longer, half an hour or 25 minutes?", "Half an hour is longer by five minutes."},
	{"紙を1枚ずつ重ねて8枚の束にした。2枚取ると何枚残る？", "6枚です。"},
	{"本棚の上にあった時計を机に置いた後、玄関に移した。時計は今どこですか？", "玄関です。"},
}
var freeControl = []string{
	"C言語で整数2個を掛ける関数を書いてください。関数だけを出力。",
	"Show the x86 NASM instruction for copying ESP into EBP. Output just one instruction.",
	"Goのfor文を使って0から2までを順に表示する短い例。",
	"Write a SQL query that deletes rows from tasks where done is 1.",
	"Why does an empty list have length zero? Answer briefly.",
	"午前10時の30分前は何時ですか。時刻だけ書いてください。",
	"湯気が白く見える仕組みを短く説明してください。",
	"Translate this sentence into Japanese: The next bus leaves at noon.",
}
