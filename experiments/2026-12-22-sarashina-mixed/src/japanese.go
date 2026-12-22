//go:build sarafm

package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type textModel struct {
	*vocab
	unk    float32
	bytes  [256]int
	escape map[int]byte
}

func newTextModel() textModel {
	return textModelFrom(root)
}
func textModelFrom(dir string) textModel {
	m := textModel{vocab: tokenizer(filepath.Join(dir, "tokenizer.model")), escape: make(map[int]byte)}
	for _, p := range m.normal {
		m.unk = min(m.unk, p.score)
	}
	m.unk -= 10
	lookup := map[string]int{}
	for id, s := range m.names {
		lookup[s] = id
	}
	for i := range 256 {
		id, ok := lookup[fmt.Sprintf("<0x%02X>", i)]
		require(ok, "no byte fallback for %d", i)
		m.bytes[i] = id
		m.escape[id] = byte(i)
	}
	return m
}

// ModelProto specifies identity normalization without dummy prefix or trimming.
// As in SentencePiece Unigram, a missing single character receives an unknown
// arc. If selected, its original bytes are retained as byte-fallback pieces.
func (v textModel) text(s string) []int {
	require(utf8.ValidString(s) && !strings.Contains(s, "▁"), "unsupported text")
	s = strings.ReplaceAll(s, " ", "▁")
	n := len(s)
	best := make([]float32, n+1)
	prev := make([]int, n+1)
	edge := make([]int, n+1)
	for j := 1; j <= n; j++ {
		best[j] = float32(math.Inf(-1))
	}
	for i, c := range s {
		span := utf8.RuneLen(c)
		one := false
		for j := i + span; j <= min(i+v.longest, n); j++ {
			p, ok := v.normal[s[i:j]]
			if !ok {
				continue
			}
			if j == i+span {
				one = true
			}
			if sc := best[i] + p.score; sc > best[j] {
				best[j], prev[j], edge[j] = sc, i, p.id
			}
		}
		if !one && best[i]+v.unk > best[i+span] {
			best[i+span] = best[i] + v.unk
			prev[i+span] = i
			edge[i+span] = -1
		}
	}
	var tokens []int
	for j := n; j > 0; j = prev[j] {
		if edge[j] == -1 {
			for b := j - 1; b >= prev[j]; b-- {
				tokens = append(tokens, v.bytes[s[b]])
			}
		} else {
			tokens = append(tokens, edge[j])
		}
	}
	slices.Reverse(tokens)
	var round strings.Builder
	for _, id := range tokens {
		if b, ok := v.escape[id]; ok {
			round.WriteByte(b)
		} else {
			round.WriteString(v.names[id])
		}
	}
	require(round.String() == s, "round trip failed")
	return tokens
}
func stripped(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
func finalData() dataset {
	v := newTextModel()
	seen, answers := map[string]bool{}, map[string]bool{}
	for _, p := range []string{"pairs.tsv", "check.tsv"} {
		raw, e := os.ReadFile(filepath.Join(oldData, p))
		check(e)
		for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
			a, b, ok := strings.Cut(string(line), "\t")
			require(ok, "tsv")
			seen[stripped(a)] = true
			answers[stripped(b)] = true
			require(slices.Equal(v.text(a), v.encode(a)) && slices.Equal(v.text(b), v.encode(b)), "tokenization changed")
		}
	}
	f, e := os.Open(path("elyza", "test.csv"))
	check(e)
	defer f.Close()
	rows, e := csv.NewReader(f).ReadAll()
	check(e)
	require(len(rows) == 101 && rows[0][0] == "input" && rows[0][1] == "output", "test data")
	var d dataset
	duplicates, repeat, byteCount, longest := 0, 0, 0, 0
	for i, p := range rows[1:] {
		question, answer := p[0], p[1]
		if seen[stripped(question)] {
			duplicates++
			continue
		}
		seen[stripped(question)] = true
		if answers[stripped(answer)] {
			repeat++
		}
		answers[stripped(answer)] = true
		start := len(d.Tokens)
		d.Begin = append(d.Begin, start)
		d.Tokens = append(d.Tokens, 9)
		d.Tokens = append(d.Tokens, v.text(question)...)
		d.Tokens = append(d.Tokens, 2, 8)
		targets := v.text(answer)
		require(len(targets) > 0, "empty output")
		for j, target := range targets {
			d.Positions = append(d.Positions, len(d.Tokens)-1)
			d.Question = append(d.Question, i+1)
			d.Targets = append(d.Targets, target)
			if j+1 != len(targets) {
				d.Tokens = append(d.Tokens, target)
			}
		}
		longest = max(longest, len(d.Tokens)-start)
	}
	d.Begin = append(d.Begin, len(d.Tokens))
	for _, id := range d.Tokens {
		if _, ok := v.escape[id]; ok {
			byteCount++
		}
	}
	fmt.Printf("questions=%d excluded_duplicates=%d repeated_answers=%d inputs=%d targets=%d longest=%d fallback_bytes_in_inputs=%d\n", len(d.Begin)-1, duplicates, repeat, len(d.Tokens), len(d.Targets), longest, byteCount)
	return d
}
func init() { actions["data"] = func(_ []string) { finalData() } }
