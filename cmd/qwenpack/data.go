package main

// Fixed before running the comparison. Each example starts a fresh cache.
// The held-out answers are never used to fit the quantizer or choose a variant.
type example struct{ Question, Answer string }

var calibrate = []example{
	{"2つの整数を足すRustの関数を書いて。", "fn add(a: i32, b: i32) -> i32 {\n    a + b\n}"},
	{"日本語で配列を説明してください。", "配列は、同じ型の要素を順番に並べたものです。添字を使って各要素を参照できます。"},
	{"Write a Go loop that prints the numbers 0 to 4.", "for i := 0; i < 5; i++ {\n    fmt.Println(i)\n}"},
	{"整数列から偶数を集めるには？", "各要素を2で割った余りが0かどうかを確認します。例えば、4と8は偶数で、3は奇数です。"},
	{"Explain RAM in one sentence.", "RAM is volatile memory used to hold data while a computer is running."},
	{"Write a recursive factorial function in C.", "unsigned factorial(unsigned n) {\n    return n < 2 ? 1 : n * factorial(n - 1);\n}"},
	{"スタックとキューの違いは？", "スタックは後に入れたものから、キューは先に入れたものから取り出します。"},
	{"What does mov eax, 42 do?", "It loads the immediate value 42 into the 32-bit EAX register."},
	{"SQLで商品名を価格の降順に取得したい。", "SELECT name FROM products ORDER BY price DESC;"},
	{"FFを16進数から10進数へ変換してください。", "15 × 16 + 15 = 255 です。"},
	{"What does the following code return?\nconst f = x => x * x;\nf(7);", "49"},
	{"変数名は何を意識すればいいですか？", "値の意味と単位を名前に含めると読みやすくなります。例えば、秒数なら elapsedSeconds が使えます。"},
}
var choose = []example{
	{"C言語で2つの整数の大きい方を返す関数を書いてください。", "int larger(int x, int y) {\n    return x > y ? x : y;\n}"},
	{"What is the output of fmt.Println(6 * 7)?", "42"},
	{"CPUのキャッシュを簡単に説明して。", "CPUがよく使うデータを一時的に保存し、メモリへのアクセス回数を減らします。"},
	{"Write a JavaScript function to double a number.", "function double(x) {\n  return 2 * x;\n}"},
	{"次の命令の実行後のeaxの値を答えて。\nmov eax, 4\nadd eax, 3", "7"},
	{"Rustで長さを返す関数を作って。対象はバイト列。", "fn size(bytes: &[u8]) -> usize {\n    bytes.len()\n}"},
	{"Translate 'Good morning' to Japanese.", "おはようございます。"},
	{"How do you read an integer from stdin in Go?", "var n int\nif _, err := fmt.Scan(&n); err != nil {\n    return err\n}"},
}
var confirm = []example{
	{"Hello と表示するGoのプログラムを書いてください。", "package main\n\nimport \"fmt\"\n\nfunc main() {\n    fmt.Println(\"Hello\")\n}"},
	{"日本の首都はどこですか。都市名だけで答えてください。", "東京"},
	{"Give one reason for using a linked list.", "Inserting an element after a known node takes constant time."},
	{"Write a C function to swap two integers using pointers.", "void swap(int *a, int *b) {\n    int t = *a;\n    *a = *b;\n    *b = t;\n}"},
	{"1から10までの整数を全部足したらいくつですか？", "55です。"},
	{"mov ebx, 8 と sub ebx, 3 を順に実行するとどうなる？", "EBXレジスタの値は5になります。"},
	{"テキストを逆順にするJavaScriptの関数を書いて。", "function reverse(s) {\n    return Array.from(s).reverse().join('');\n}"},
	{"Which SQL statement returns the number of rows in a table called books?", "SELECT COUNT(*) FROM books;"},
}
