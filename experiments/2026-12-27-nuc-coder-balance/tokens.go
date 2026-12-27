// Pin the expected input IDs with the Go tokenizer, independently of the EFI.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

func main() {
	tok, err := qwen.OpenTokenizer("build/asm-comparison/qwen-1.5b")
	if err != nil {
		log.Fatal(err)
	}
	var questions []string
	if err := json.NewDecoder(os.Stdin).Decode(&questions); err != nil {
		log.Fatal(err)
	}
	ids := make([][]int, len(questions))
	for i, q := range questions {
		ids[i] = tok.Prompt(q)
	}
	if err := json.NewEncoder(os.Stdout).Encode(ids); err != nil {
		log.Fatal(err)
	}
}
