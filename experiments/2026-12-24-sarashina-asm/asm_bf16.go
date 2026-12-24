//go:build sarafm

// Compiled with the existing Mac evaluation sources by run.sh.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type asmResult struct {
	Prompt    string
	InputIDs  []int
	OutputIDs []int
	Stop      string
	Answer    string
}

func init() {
	actions["asm-bf16"] = func(args []string) {
		require(len(args) == 1, "expected output directory")
		prompts := []string{
			"x86 asmで'Hello World!'を出力するプログラムを書いて",
			"Linux x86 32bit NASMで、int 0x80とsys_writeを使ってHello World!を表示してください。説明不要。コードのみ出力してください。",
			"mov eax, 10\nmov ebx, 20\nadd eax, ebx\nmov ebx, 5\nsub eax, ebx\n以上を実行した後のeaxの値はいくつですか？数字のみ回答してください。",
		}
		v := newTextModel()
		const limit = 256
		var results []asmResult
		for i, p := range prompts {
			ids := promptIDs(v, p)
			if i < 2 {
				require(len(ids) == []int{19, 40}[i], "input length %d", len(ids))
			}
			require(v.decoded(ids[1:len(ids)-2]) == p, "prompt round trip")
			fmt.Printf("Q%d input=%d ids=%v\n", i+1, len(ids), ids)
			results = append(results, asmResult{Prompt: p, InputIDs: ids, Stop: "limit"})
		}
		w := modelFor("bf16")
		defer w.file.Close()
		require(w.group == 0 && filepath.Ext(w.file.Name()) == ".safetensors", "expected original weights")
		fmt.Println("source", w.file.Name())
		w, _ = resident(w)
		for i := range results {
			r := &results[i]
			kv := newKV(w.architecture, len(r.InputIDs)+limit)
			input := r.InputIDs
			for step := 0; step < limit; step++ {
				logits := kv.advance(w, input, true)
				next, _ := normalize(logits)
				if next == 2 {
					r.Stop = "eos"
					break
				}
				r.OutputIDs = append(r.OutputIDs, next)
				input = []int{next}
			}
			r.Answer = v.decoded(r.OutputIDs)
			fmt.Printf("Q%d output=%d stop=%s\n%s\n", i+1, len(r.OutputIDs), r.Stop, r.Answer)
			raw, e := json.MarshalIndent(r, "", "  ")
			check(e)
			check(os.WriteFile(filepath.Join(args[0], fmt.Sprintf("q%d.json", i+1)), append(raw, '\n'), 0644))
		}
	}
}
