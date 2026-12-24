//go:build sarafm || qwencheck

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// llama-tokenize 0.7.0 (620d2225c), --offline --ids --no-bos --stdin.
// The vocabulary-only GGUF used Qwen's tokenizer.json, GPT-2 BPE and
// tokenizer.ggml.pre=qwen2. Both model sizes use the same tokenizer.
func TestQwenInputIDs(t *testing.T) {
	prefix := []int{151644, 8948, 198, 2610, 525, 1207, 16948, 11, 3465, 553, 54364, 14817, 13, 1446, 525, 264, 10950, 17847, 13, 151645, 198, 151644, 872, 198}
	suffix := []int{151645, 198, 151644, 77091, 198}
	questions := [][]int{
		{87, 23, 21, 32828, 16161, 6, 9707, 4337, 31383, 29412, 20221, 47534, 53826, 141455, 29412, 133686},
		{46324, 856, 23, 21, 220, 18, 17, 4489, 16086, 44, 16161, 5373, 396, 220, 15, 87, 23, 15, 19182, 7791, 9165, 132408, 9707, 4337, 0, 29412, 51463, 134093, 1773, 44818, 105, 30858, 100148, 1773, 140653, 131589, 20221, 47534, 134093, 1773},
		{29961, 36252, 11, 220, 16, 15, 198, 29961, 79296, 11, 220, 17, 15, 198, 718, 36252, 11, 79296, 198, 29961, 79296, 11, 220, 20, 198, 1966, 36252, 11, 79296, 198, 70589, 29412, 127231, 22243, 54951, 133934, 40144, 15767, 19457, 97, 15322, 124733, 58639, 131938, 11319, 82587, 131589, 102104, 134093, 1773},
	}
	for _, model := range []string{"qwen-0.5b", "qwen-1.5b"} {
		t.Run(model, func(t *testing.T) {
			dir := filepath.Join("../../build/asm-comparison", model)
			if _, err := os.Stat(filepath.Join(dir, "tokenizer.json")); os.IsNotExist(err) {
				t.Skip("download tokenizer assets with fetch.sh config")
			}
			q := newQwenTokenizer(dir)
			if !(q.isEOS(151643) && q.isEOS(151645)) || q.isEOS(151644) {
				t.Fatal("EOS IDs")
			}
			for i, words := range questions {
				var ref struct{ Prompt string }
				raw, err := os.ReadFile(fmt.Sprintf("../2026-12-24-sarashina-asm/q%d.json", i+1))
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(raw, &ref); err != nil {
					t.Fatal(err)
				}
				want := slices.Concat(prefix, words, suffix)
				if got := q.prompt(ref.Prompt); !slices.Equal(got, want) || q.decode(words) != ref.Prompt {
					t.Fatalf("Q%d got %v, want %v", i+1, got, want)
				}
			}
		})
	}
}
