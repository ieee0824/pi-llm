//go:build sarafm

package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"strings"
	"unicode/utf8"
)

// Subset of the SentencePiece ModelProto used by the two pinned tokenizers.
// This evaluator only accepts known normal pieces and fixed control tokens.
func proto(b []byte, f func(int, uint64, []byte)) {
	take := func() uint64 { u, n := binary.Uvarint(b); require(n > 0, "proto varint"); b = b[n:]; return u }
	for len(b) > 0 {
		key := take()
		field := int(key >> 3)
		switch key & 7 {
		case 0:
			f(field, take(), nil)
		case 1:
			f(field, le.Uint64(b), nil)
			b = b[8:]
		case 2:
			n := take()
			f(field, 0, b[:n])
			b = b[n:]
		case 5:
			f(field, uint64(le.Uint32(b)), nil)
			b = b[4:]
		default:
			panic("unexpected proto field")
		}
	}
}

type piece struct {
	id    int
	score float32
}
type vocab struct {
	names   []string
	normal  map[string]piece
	longest int
}

func tokenizer(file string) *vocab {
	raw, err := os.ReadFile(file)
	check(err)
	v := &vocab{normal: make(map[string]piece)}
	unigram, identity, noPrefix := false, false, false
	proto(raw, func(key int, u uint64, data []byte) {
		switch key {
		case 1:
			var name string
			var score float32
			kind := uint64(1)
			proto(data, func(k int, n uint64, p []byte) {
				switch k {
				case 1:
					name = string(p)
				case 2:
					score = math.Float32frombits(uint32(n))
				case 3:
					kind = n
				}
			})
			if kind == 1 {
				v.normal[name] = piece{len(v.names), score}
				v.longest = max(v.longest, len(name))
			}
			v.names = append(v.names, name)
		case 2:
			proto(data, func(k int, n uint64, _ []byte) {
				if k == 3 {
					unigram = n == 1
				}
			})
		case 3:
			proto(data, func(k int, n uint64, p []byte) {
				if k == 1 {
					identity = string(p) == "identity"
				}
				if k == 3 {
					noPrefix = n == 0
				}
			})
		}
	})
	require(unigram && identity && noPrefix && len(v.names) == 102400 && v.names[2] == "</s>" && v.names[8] == "<|assistant|>" && v.names[9] == "<|user|>", "unexpected tokenizer")
	return v
}
func (v *vocab) encode(text string) []int {
	require(!strings.ContainsAny(text, " \n\t▁") && utf8.ValidString(text), "unsupported input %q", text)
	n := len(text)
	dp := make([]float32, n+1)
	last := make([]int, n+1)
	ids := make([]int, n+1)
	for i := 1; i <= n; i++ {
		dp[i] = float32(math.Inf(-1))
		last[i] = -1
	}
	for i := range text {
		for j := i + 1; j <= min(n, i+v.longest); j++ {
			if p, ok := v.normal[text[i:j]]; ok && dp[i]+p.score > dp[j] {
				dp[j] = dp[i] + p.score
				last[j] = i
				ids[j] = p.id
			}
		}
	}
	var result []int
	for i := n; i > 0; i = last[i] {
		require(last[i] >= 0, "missing piece %q", text)
		result = append(result, ids[i])
	}
	var round strings.Builder
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	for _, id := range result {
		round.WriteString(v.names[id])
	}
	require(round.String() == text, "tokenizer round trip")
	return result
}

type dataset struct {
	Tokens, Begin, Positions, Targets, Question []int
}

func prompts(file string, v *vocab) dataset {
	data, err := os.ReadFile(file)
	check(err)
	var d dataset
	questions, answers := map[string]bool{}, map[string]bool{}
	for index, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		q, a, ok := strings.Cut(string(line), "\t")
		require(ok && a != "" && q != "" && !questions[q] && !answers[a], "bad pair %d", index+1)
		questions[q], answers[a] = true, true
		d.Begin = append(d.Begin, len(d.Tokens))
		// Actual chat template with one user turn, no tools or system message.
		d.Tokens = append(d.Tokens, 9)
		d.Tokens = append(d.Tokens, v.encode(q)...)
		d.Tokens = append(d.Tokens, 2, 8)
		answ := v.encode(a)
		for j, y := range answ {
			d.Positions = append(d.Positions, len(d.Tokens)-1)
			d.Targets = append(d.Targets, y)
			d.Question = append(d.Question, index+1)
			if j+1 < len(answ) {
				d.Tokens = append(d.Tokens, y)
			}
		}
	}
	d.Begin = append(d.Begin, len(d.Tokens))
	return d
}
