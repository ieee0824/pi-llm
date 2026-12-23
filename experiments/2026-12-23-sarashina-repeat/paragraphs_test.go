//go:build sarafm

// Run in the pinned mixed runner to use its existing Sarashina tokenizer.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Count new windows against previous paragraphs only, including all
// positions of a window that occurs twice within the present paragraph.
func newWindows(prev []string, row []rune, n int) (int, int) {
	total := max(0, len(row)-n+1)
	fresh := 0
	for i := 0; i < total; i++ {
		w := string(row[i : i+n])
		if !slices.ContainsFunc(prev, func(p string) bool { return strings.Contains(p, w) }) {
			fresh++
		}
	}
	return fresh, total
}

func TestNewWindows(t *testing.T) {
	for _, c := range []struct {
		row             string
		n, fresh, total int
	}{
		{"aaaa", 2, 3, 3}, {"bc", 2, 1, 1}, {"abb", 2, 0, 2}, {"a", 3, 0, 0},
	} {
		a, b := newWindows([]string{"abb", "cd"}, []rune(c.row), c.n)
		if a != c.fresh || b != c.total {
			t.Fatal(c, a, b)
		}
	}
}

// Return 1-based positions in the re-encoded reply, leaving out chat
// control IDs. Verify that no piece spans a paragraph boundary.
func paragraphStarts(v textModel, rows []string, lead, join string) []int {
	var ids, starts []int
	for i, p := range rows {
		if i == 0 {
			ids = v.text(lead)
		} else {
			ids = append(ids, v.text(join)...)
		}
		starts = append(starts, len(ids)+1)
		ids = append(ids, v.text(p)...)
	}
	if !slices.Equal(ids, v.text(lead+strings.Join(rows, join))) {
		panic("piece spans boundary")
	}
	return starts
}

func TestReportParagraphs(t *testing.T) {
	base := os.Getenv("PI_LLM_ROOT")
	if base == "" {
		t.Skip("set PI_LLM_ROOT to the pi-llm repository")
	}
	t.Chdir(base)
	const dir = "build/sarashina/repeat-20261223"
	raw, err := os.ReadFile(filepath.Join(dir, "paragraphs.txt"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	v := newTextModel()
	if n := 3 + len(v.text("リーマン予想について考えて")); n != 7 {
		t.Fatal(n)
	}
	full := paragraphStarts(v, rows, "\n\n", "\n\n\n")
	alt := paragraphStarts(v, rows, "", "\n\n")
	var result bytes.Buffer
	fmt.Fprintln(&result, "paragraph,first_char,chars,first_token_estimate,alternate_first_token_estimate,tokens_estimate,sentences,repeated_sentences,paragraph_first_seen,new4,total4,new8,total8,new16,total16")
	start := 1
	sentences := map[string]int{}
	for i, p := range rows {
		if !strings.HasSuffix(p, "。") {
			t.Fatal("expected a complete paragraph", i+1)
		}
		runes := []rune(p)
		clauses := strings.Split(strings.TrimSuffix(p, "。"), "。")
		copies := 0
		for j, s := range clauses {
			if k := sentences[s]; k > 0 {
				t.Logf("paragraph %d sentence %d first seen at paragraph %d", i+1, j+1, k)
				copies++
			}
		}
		for _, s := range clauses {
			if sentences[s] == 0 {
				sentences[s] = i + 1
			}
		}
		fmt.Fprintf(&result, "%d,%d,%d,%d,%d,%d,%d,%d,%d", i+1, start, len(runes), full[i], alt[i], len(v.text(p)), len(clauses), copies, slices.Index(rows, p)+1)
		for _, n := range []int{4, 8, 16} {
			fresh, total := newWindows(rows[:i], runes, n)
			fmt.Fprintf(&result, ",%d,%d", fresh, total)
		}
		result.WriteByte('\n')
		start += len(runes)
	}
	t.Logf("source_sha256=%x", sha256.Sum256(raw))
	if err := os.WriteFile(filepath.Join(dir, "paragraphs.csv"), result.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}
