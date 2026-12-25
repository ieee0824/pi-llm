//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func teacherPrompts() []string {
	var out []string
	for _, lang := range []string{"C", "Go", "Python", "Rust", "JavaScript", "C++", "Java", "TypeScript", "Swift", "Ruby"} {
		for _, task := range []string{
			"find the smallest element of an array", "validate an email address", "count vowels in a string", "check primality",
			"calculate the area of a triangle", "open a file and count lines", "convert Celsius to Fahrenheit", "print a multiplication table",
			"compute a factorial recursively", "merge two lists", "trim trailing spaces", "convert a decimal integer to binary",
			"replace a substring", "generate a list of Fibonacci numbers", "compute a running average", "count set bits",
			"reverse a queue", "transpose a matrix", "parse a date", "implement a stack",
			"print the alphabet", "split a sentence into words", "multiply two matrices", "count the number of digits of an integer",
			"convert an RGB color to hex", "calculate the Euclidean distance", "sample a random point in the unit circle", "compute the length of the longest word",
			"test if a string contains a digit", "allocate a buffer and fill it with zeros", "find a path in a maze", "rotate an array in place",
		} {
			out = append(out, "Write a "+lang+" function to "+task+". Code only.", "How do I "+task+" in "+lang+"? Give a short example.")
		}
		for _, task := range []string{
			"文字列を逆順にする", "九九の表を作る", "西暦からうるう年かどうかを調べる", "入力値が偶数か判定する", "二分探索を行う", "円の面積を計算する",
			"CSVを読み込む", "整数の符号を反転する", "関数の実行時間を測る", "二つの数の最大公約数を求める", "ファイルに日時を追記する", "テキストからURLを抜き出す",
			"正の整数を足し合わせる", "文字列の長さを返す", "小数点以下の桁を丸める", "10から1まで数える",
		} {
			out = append(out, lang+"で"+task+"プログラムを作ってください。コードだけで。")
		}
	}
	for _, topic := range []string{"recursion", "cache locality", "floating-point rounding", "test-driven development", "the Unix pipe", "a queue", "virtual memory", "a relational database", "UTF-8", "garbage collection", "binary search trees", "a compiler", "fixed point arithmetic", "constant time complexity", "an interrupt", "a transaction"} {
		out = append(out, "Explain "+topic+" in one paragraph.", topic+"について日本語で簡潔に説明して。")
	}
	g := rand.New(rand.NewPCG(212, 808))
	g.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// Check independence against sequential one-stream generation before
// collecting calibration data. Different SGEMM widths can round differently.
func checkRows(m q.Model, tok *q.Tokenizer) {
	var batch, single []*reference
	var next []int
	for _, p := range []string{"A", "月の満ち欠けを説明して。", "What are the possible causes of a bad estimate of the length of a trip?"} {
		a, b := &reference{m: m}, &reference{m: m}
		ids := tok.Prompt(p)
		a.forward(ids[:len(ids)-1], 1)
		b.forward(ids[:len(ids)-1], 1)
		batch = append(batch, a)
		single = append(single, b)
		next = append(next, ids[len(ids)-1])
	}
	maxErr := 0.0
	for range 3 {
		y := batch[0].forwardRows(next, len(next), batch)
		for i, r := range single {
			z := r.forward(next[i:i+1], 1)
			row := y[q.V*i:][:pieces]
			a, _ := top(row)
			b, _ := top(z[:pieces])
			for k, v := range row {
				maxErr = max(maxErr, math.Abs(float64(v-z[k])))
			}
			if a != b || batch[i].pos != r.pos || math.IsNaN(maxErr) || maxErr > 0.05 {
				panic(fmt.Sprint("independent forward mismatch ", i, " ", maxErr, " ", a, " ", b))
			}
			next[i] = a
		}
	}
	fmt.Printf("independence 3 streams x 3 steps max_abs=%.7g top1=9/9\n", maxErr)
}

func generate(m q.Model, tok *q.Tokenizer, prompts []string, limit int) []sample {
	set := make([]sample, len(prompts))
	var refs []*reference
	var idx, next []int
	for i, p := range prompts {
		ids := tok.Prompt(p)
		r := &reference{m: m}
		r.forward(ids[:len(ids)-1], 1)
		set[i] = sample{Kind: "teacher", IDs: ids}
		refs = append(refs, r)
		idx = append(idx, i)
		next = append(next, ids[len(ids)-1])
	}
	for step := 0; len(refs) > 0 && step < limit; step++ {
		var hidden []float32
		refs[0].observe = func(key string, x []float32, k int) {
			if key == q.Emb {
				hidden = x
			}
		}
		y := refs[0].forwardRows(next, len(next), refs)
		refs[0].observe = nil
		n := 0
		for j, i := range idx {
			a, b := top(y[j*q.V:][:pieces])
			s := &set[i]
			if refs[j].pos != len(s.IDs) {
				panic("teacher position")
			}
			s.Tail++
			s.IDs = append(s.IDs, a)
			s.Top = append(s.Top, a)
			s.Runner = append(s.Runner, b)
			s.Hidden = append(s.Hidden, hidden[d*j:][:d]...)
			if a != 151643 && a != 151645 {
				refs[n] = refs[j]
				idx[n] = i
				next[n] = a
				n++
			}
		}
		refs, idx, next = refs[:n], idx[:n], next[:n]
	}
	return set
}

const teacherBatch = 64

func shard(i int) string { return fmt.Sprintf("teacher-%03d", i) }
func teacher()           { runTeacher(teacherPrompts(), 112, shard) }
func runTeacher(ps []string, limit int, shard func(int) string) {
	m, tok := model(), tokenizer()
	checkRows(m, tok)
	fmt.Printf("n=%d prompts_sha=%x limit=%d batch=%d\n", len(ps), sha256.Sum256([]byte(fmt.Sprint(ps))), limit, teacherBatch)
	i := -1
	for b := range slices.Chunk(ps, teacherBatch) {
		i++
		start := time.Now()
		var set []sample
		name := shard(i)
		if _, err := os.Stat(work + "/" + name + ".gob"); err == nil {
			load(name, &set)
		} else {
			set = generate(m, tok, b, limit)
			save(name+".partial", set)
			check(os.Rename(work+"/"+name+".partial.gob", work+"/"+name+".gob"))
		}
		count := 0
		if len(set) != len(b) {
			panic("stale teacher group")
		}
		for j, s := range set {
			if !slices.Equal(s.IDs[:len(s.IDs)-s.Tail], tok.Prompt(b[j])) || s.Tail != len(s.Hidden)/d || !slices.Equal(s.Top, s.IDs[len(s.IDs)-s.Tail:]) {
				panic("stale teacher sample")
			}
			count += s.Tail
		}
		fmt.Printf("%s size=%d generated=%d sha=%x seconds=%.2f\n", name, len(set), count, sha256.Sum256(read(work+"/"+name+".gob")), time.Since(start).Seconds())
	}
}
