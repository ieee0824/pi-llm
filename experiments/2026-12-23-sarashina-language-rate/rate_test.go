//go:build sarafm

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// Use the exact fixed sentences in the lab record, omitting chat markers and EOS.
func TestLanguageRate(t *testing.T) {
	base := os.Getenv("PI_LLM_ROOT")
	if base == "" {
		t.Fatal("set PI_LLM_ROOT")
	}
	raw, err := os.ReadFile(filepath.Join(base, "experiments/2026-12-23-sarashina-language-rate.md"))
	if err != nil {
		t.Fatal(err)
	}
	tok := textModelFrom(filepath.Join(base, root))
	seen := make(map[string]bool)
	var rows strings.Builder
	rows.WriteString("pair\tlang\ttext\ttokens\tchars\tcols\tbyte_ids\tids\tpieces\n")
	n := 0
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Split(line, " | ")
		if !strings.HasPrefix(line, fmt.Sprintf("| %d | ", n+1)) || len(fields) != 3 {
			continue
		}
		n++
		for lang, text := range []string{fields[1], strings.TrimSuffix(fields[2], " |")} {
			if seen[text] || text == "" {
				t.Fatal("duplicate or empty text")
			}
			seen[text] = true
			ids := tok.text(text)
			if tok.decoded(ids) != text {
				t.Fatal("round trip")
			}
			chars := utf8.RuneCountInString(text)
			cols := chars
			for _, r := range text {
				if r >= 128 {
					cols++
				}
				if (r < 128) != (lang == 1) {
					t.Fatal("unexpected character width", text)
				}
			}
			var numbers, pieces []string
			byteIDs := 0
			for _, id := range ids {
				if _, ok := tok.escape[id]; ok {
					byteIDs++
				}
				numbers = append(numbers, strconv.Itoa(id))
				pieces = append(pieces, tok.names[id])
			}
			fmt.Fprintf(&rows, "%d\t%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\n", n, []string{"ja", "en"}[lang], text, len(ids), chars, cols, byteIDs, strings.Join(numbers, ","), strings.Join(pieces, "|"))
		}
	}
	if n != 8 {
		t.Fatalf("got %d pairs", n)
	}
	if err := os.WriteFile(os.Getenv("RATE_TSV"), []byte(rows.String()), 0644); err != nil {
		t.Fatal(err)
	}
}
