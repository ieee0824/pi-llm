//go:build nuc_pyguide

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func check(e error) {
	if e != nil {
		panic(e)
	}
}

func main() {
	if len(os.Args) != 2 {
		panic("specify input directory")
	}
	dir := os.Args[1]
	data, err := os.ReadFile(dir + "/questions.json")
	check(err)
	var qs []string
	check(json.Unmarshal(data, &qs))
	if len(qs) != 512 {
		panic("bad training set")
	}
	t, err := q.OpenTokenizer("build/asm-comparison/qwen-3b")
	check(err)
	rows := [][]int{t.Prompt("1+1は？ 数字だけで答えて。")}
	for _, s := range qs {
		rows = append(rows, t.Prompt(s))
	}
	ids, err := json.Marshal(rows)
	check(err)
	check(os.WriteFile(dir+"/inputs.json", ids, 0644))
	fmt.Printf("input_sha256=%x\n", sha256.Sum256(ids))
}
