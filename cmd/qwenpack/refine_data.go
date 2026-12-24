package main

// Additional calibration and a second, disjoint check for the optional
// refinement experiment. The original comparison never reads these answers.
var moreCode = []example{
	{"Goでintのスライスを合計する関数を書いて。", "func sum(a []int) int {\n    s := 0\n    for _, v := range a {\n        s += v\n    }\n    return s\n}"},
	{"How do I count Unicode scalar values in Rust?", "Use s.chars().count(). A scalar value can be part of a larger grapheme cluster."},
	{"配列から重複を消すJavaScriptの例を1行で。", "const unique = [...new Set(values)];"},
	{"Cで長さnのint配列を逆順に並べる。", "void reverse(int *a, size_t n) {\n    for (size_t i = 0; i < n / 2; ++i) {\n        int x = a[i];\n        a[i] = a[n - 1 - i];\n        a[n - 1 - i] = x;\n    }\n}"},
	{"Return true if a byte is an ASCII letter. Use C.", "int letter(unsigned char c) {\n    return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z');\n}"},
	{"型推論は何に役立つ？", "式から型が分かるときに、変数の型を繰り返し書く手間を省けます。"},
	{"Explain a race condition in two sentences.", "The observed result depends on how operations from several tasks interleave. Two threads can both read the same counter and lose an increment."},
	{"Rustでオプションの中身に1を足す例。", "fn increment(x: Option<i32>) -> Option<i32> {\n    x.map(|v| v + 1)\n}"},
	{"Goで文字列をカンマ区切りで分割して空白を除去。", "fields := strings.Split(line, \",\")\nfor i, s := range fields {\n    fields[i] = strings.TrimSpace(s)\n}"},
	{"SQLで部署ごとの平均給与を得たい。", "SELECT department, AVG(salary) AS average_salary\nFROM employees\nGROUP BY department;"},
	{"What does a Unix file descriptor refer to?", "A file descriptor is a small integer a process uses to refer to an open file, socket or pipe."},
	{"2進数の1101は10進数だと？", "8 + 4 + 1 = 13 です。"},
	{"Write x86 assembly to load the sum of EBX and ECX into EAX.", "mov eax, ebx\nadd eax, ecx"},
	{"Cのsizeofとstrlenの違いは？", "sizeofは対象の型が占めるバイト数を返します。strlenは文字列の先頭から終端のゼロまでのバイト数を、終端を除いて数えます。"},
	{"Implement an integer maximum over a nonempty slice in Rust.", "fn largest(xs: &[i32]) -> i32 {\n    *xs.iter().max().unwrap()\n}"},
	{"Write a JS function that greets someone by name.", "function greet(name) {\n  return 'Hello, ' + name + '!';\n}"},
	{"Goで10秒を表す定数を宣言する。", "const timeout = 10 * time.Second"},
	{"Rustで文字列の末尾の改行だけを取り除く方法は？", "let line = text.trim_end_matches(['\\r', '\\n']);"},
	{"How do you print a line using puts?", "#include <stdio.h>\nint main(void) {\n    puts(\"Example\");\n    return 0;\n}"},
	{"メモリを確保したまま解放しないと何が起こる？", "不要になった領域が残り続け、プログラムが利用できるメモリが少なくなります。"},
}

var recheck = []example{
	{"C言語で与えられた整数が負か判定する関数を書いて。", "int is_negative(int value) {\n    return value < 0;\n}"},
	{"Goで文字列のスライスを改行で連結するには？", "result := strings.Join(lines, \"\\n\")"},
	{"次の出力を答えてください。\nlet x = 3; console.log(x + 8);", "11"},
	{"JavaScriptで数列の先頭の要素を除いた新しい配列を返す。", "function tail(items) {\n    return items.slice(1);\n}"},
	{"Return the area of a circle in Go using math.Pi.", "func area(r float64) float64 {\n    return math.Pi * r * r\n}"},
	{"この命令のあとECXはいくつ？\nmov ecx, 9\ndec ecx", "8"},
	{"Rustで文字列に猫という文字を含むか確認する関数を作って。", "fn contains_cat(s: &str) -> bool {\n    s.contains('猫')\n}"},
	{"Write a query to fetch the three most recent posts.", "SELECT * FROM posts ORDER BY created_at DESC LIMIT 3;"},
	{"Explain the purpose of a unit test.", "A unit test checks that a small part of a program behaves as expected for a given input."},
	{"インデックスを付けると検索が速いのはなぜですか？", "目的の行の位置を絞り込めるため、すべての行を順番に読む必要がなくなります。"},
	{"What is the bitwise OR of 0x10 and 0x03?", "0x13"},
	{"Cでfloatの引数の絶対値を返すには？", "#include <math.h>\nfloat magnitude(float x) {\n    return fabsf(x);\n}"},
}
