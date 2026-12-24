//go:build qwf

package main

// New, disjoint continuations for the secondary multiplier experiment.
// The primary pruning result is never selected on these examples.
var freshScale = []example{
	{"Write a C macro named COUNT_OF for the number of elements in an array.", "#define COUNT_OF(a) (sizeof(a) / sizeof((a)[0]))"},
	{"C言語でポインタpがNULLのときに関数からすぐ戻るには？ 戻り値なし。", "if (p == NULL) return;"},
	{"In Go initialize a map from string keys to bool values named seen.", "seen := make(map[string]bool)"},
	{"Goで3秒待つコードを1行で書いてください。", "time.Sleep(3 * time.Second)"},
	{"In Rust, return a shared reference to the first byte of data using Option.", "data.first()"},
	{"RustのVecに整数7を追加する例。変数名はv。", "v.push(7);"},
	{"SQLでitemsテーブルのpriceの最大値を調べたい。", "SELECT MAX(price) FROM items;"},
	{"Give an SQL query listing all names in people whose age is under 18.", "SELECT name FROM people WHERE age < 18;"},
	{"JavaScriptで数値の配列aを昇順に並べる1文。", "a.sort((x, y) => x - y);"},
	{"How do you test whether a value called arg is an array in JavaScript?", "Array.isArray(arg)"},
	{"x86の命令 mov ecx, 15 と and ecx, 6 を順に実行したときのECXの値は？", "6"},
	{"Which instruction returns from a near procedure on x86? Only the mnemonic.", "ret"},
	{"Why do text editors offer an undo stack?", "It lets users reverse recent edits in the opposite order from which they were made."},
	{"What does a linker do with object files?", "It combines them and resolves references between their symbols."},
	{"What is the difference between a bit and a byte?", "A bit holds one binary digit. A byte usually contains eight bits."},
	{"配列の添字が0から始まるとき、長さが12の配列の最後の添字は？", "11"},
	{"UTF-8で英大文字Aを保存するには何バイト必要ですか？", "1バイトです。"},
	{"キャッシュのヒット率とは何を数えた割合ですか？", "全アクセスのうち、必要なデータがキャッシュにあった割合です。"},
	{"「犬が庭で走っている」を自然な英語にしてください。", "A dog is running in the garden."},
	{"Translate into Japanese: She left the book on the train.", "彼女は電車に本を置き忘れました。"},
	{"朝7時25分の40分後は何時ですか？", "8時5分です。"},
	{"健は自転車で駅まで行き、そこから電車で海に行った。駅までは何を使った？", "自転車です。"},
	{"A shop sells four notebooks for three dollars each. What is the total?", "12 dollars."},
	{"A yellow marble is moved from a jar to a bag, then from the bag to a box. Where is it now?", "In the box."},
}
var freeScale = []string{
	"In C, write a function that tests whether an unsigned integer is odd. Code only.",
	"Rustの関数でi32の3乗を返して。コードだけ。",
	"Show the Linux 32-bit x86 NASM instructions for an exit status of zero using int 0x80.",
	"Goで変数xとyの値を交換する1行だけを書いて。",
	"Write SQL to fetch each unique author from the articles table, sorted alphabetically.",
	"なぜ夜になると空が暗くなるのか、一文で教えて。",
	"映画の開始は18時15分です。20分前には着きたい。何時に着けばよい？",
	"Explain in a single short sentence what a queue does.",
}
