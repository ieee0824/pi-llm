//go:build sarafm || qwencheck

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// This is the single-user, no-tools branch of both Coder Instruct
// templates. The three fixed questions are already NFC and contain no
// special-token literals. This isn't a general chat-template renderer.
const qwenSystem = "You are Qwen, created by Alibaba Cloud. You are a helpful assistant."

type qwenTokenizer struct {
	pieces   map[string]int
	text     map[int]string
	ranks    map[string]int
	byteRune [256]rune
}

func newQwenTokenizer(dir string) *qwenTokenizer {
	var t struct {
		Model struct {
			Vocab  map[string]int
			Merges []string
		}
		Added []struct {
			ID      int
			Content string
		} `json:"added_tokens"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "tokenizer.json"))
	if err != nil {
		panic(err)
	}
	if err = json.Unmarshal(b, &t); err != nil {
		panic(err)
	}
	q := &qwenTokenizer{pieces: t.Model.Vocab, text: make(map[int]string, len(t.Model.Vocab)), ranks: make(map[string]int, len(t.Model.Merges))}
	// GPT-2's reversible byte-to-Unicode mapping is used inside the BPE.
	back := make(map[rune]byte, 256)
	next := rune(256)
	for i := range q.byteRune {
		r := rune(i)
		if i < 33 || (i > 126 && i < 161) || i == 173 {
			r = next
			next++
		}
		q.byteRune[i] = r
		back[r] = byte(i)
	}
	for s, id := range q.pieces {
		var raw strings.Builder
		for _, r := range s {
			c, ok := back[r]
			if !ok {
				panic("invalid Qwen byte rune")
			}
			raw.WriteByte(c)
		}
		q.text[id] = raw.String()
	}
	for _, a := range t.Added {
		q.text[a.ID] = a.Content
		q.pieces[a.Content] = a.ID
	}
	for rank, pair := range t.Model.Merges {
		q.ranks[pair] = rank
	}
	if q.text[151643] != "<|endoftext|>" || q.text[151644] != "<|im_start|>" || q.text[151645] != "<|im_end|>" {
		panic("unexpected Qwen special tokens")
	}
	return q
}

// The two IDs listed in generation_config.json for these checkpoints.
func (q *qwenTokenizer) isEOS(id int) bool { return id == 151645 || id == 151643 }

func (q *qwenTokenizer) decode(ids []int) string {
	var b strings.Builder
	for _, id := range ids {
		piece, ok := q.text[id]
		if !ok {
			panic("unknown Qwen token ID")
		}
		b.WriteString(piece)
	}
	return strings.ToValidUTF8(b.String(), "�")
}

// The tokenizer.json Split pattern with its negative lookahead implemented
// by leaving a final whitespace character for the next piece below.
const qwenSpace = `\s\v\x{85}\p{Z}`

var qwenSplit = regexp.MustCompile(`^(?:(?i:'s|'t|'re|'ve|'m|'ll|'d)|[^\r\n\p{L}\p{N}]?\p{L}+|\p{N}| ?[^` + qwenSpace + `\p{L}\p{N}]+[\r\n]*|[` + qwenSpace + `]*[\r\n]+|([` + qwenSpace + `]+))`)

func (q *qwenTokenizer) encode(s string) []int {
	var ids []int
	for len(s) > 0 {
		match := qwenSplit.FindStringSubmatch(s)
		if match == nil {
			panic("unmatched Qwen text")
		}
		part := match[0]
		if match[1] != "" && len(part) < len(s) {
			_, size := utf8.DecodeLastRuneInString(part)
			if len(part) > size {
				part = part[:len(part)-size]
			}
		}
		s = s[len(part):]
		pieces := make([]string, len(part))
		for i := 0; i < len(part); i++ {
			pieces[i] = string(q.byteRune[part[i]])
		}
		for len(pieces) > 1 {
			best, idx := len(q.ranks), -1
			for i := 1; i < len(pieces); i++ {
				if rank, ok := q.ranks[pieces[i-1]+" "+pieces[i]]; ok && rank < best {
					best, idx = rank, i
				}
			}
			if idx < 0 {
				break
			}
			pieces[idx-1] += pieces[idx]
			pieces = append(pieces[:idx], pieces[idx+1:]...)
		}
		for _, piece := range pieces {
			id, ok := q.pieces[piece]
			if !ok {
				panic("missing Qwen BPE piece")
			}
			ids = append(ids, id)
		}
	}
	return ids
}

func (q *qwenTokenizer) prompt(s string) []int {
	ids := []int{151644}
	ids = append(ids, q.encode("system\n"+qwenSystem)...)
	ids = append(ids, 151645, 198, 151644)
	ids = append(ids, q.encode("user\n"+s)...)
	ids = append(ids, 151645, 198, 151644)
	ids = append(ids, q.encode("assistant\n")...)
	if q.decode(ids) != "<|im_start|>system\n"+qwenSystem+"<|im_end|>\n<|im_start|>user\n"+s+"<|im_end|>\n<|im_start|>assistant\n" {
		panic("invalid Qwen chat round trip")
	}
	return ids
}
