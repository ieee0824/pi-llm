package qwen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Single-user template. User text is encoded as ordinary BPE bytes.
const System = "You are Qwen, created by Alibaba Cloud. You are a helpful assistant."

type Tokenizer struct {
	pieces   map[string]int
	text     map[int]string
	ranks    map[string]int
	byteRune [256]rune
}

func OpenTokenizer(dir string) (*Tokenizer, error) {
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
	b, err := CheckFile(filepath.Join(dir, "tokenizer.json"), TokenizerSHA)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	q := &Tokenizer{pieces: t.Model.Vocab, text: make(map[int]string, len(t.Model.Vocab)), ranks: make(map[string]int, len(t.Model.Merges))}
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
	return q, nil
}

// The two IDs listed in generation_config.json for these checkpoints.
func (q *Tokenizer) IsEOS(id int) bool { return id == 151645 || id == 151643 }

func (q *Tokenizer) Decode(ids []int) string {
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

func (q *Tokenizer) Encode(s string) []int {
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

func (q *Tokenizer) Prompt(s string) []int {
	s = norm.NFC.String(s)
	ids := []int{151644}
	ids = append(ids, q.Encode("system\n"+System)...)
	ids = append(ids, 151645, 198, 151644)
	ids = append(ids, q.Encode("user\n"+s)...)
	ids = append(ids, 151645, 198, 151644)
	ids = append(ids, q.Encode("assistant\n")...)
	if q.Decode(ids) != "<|im_start|>system\n"+System+"<|im_end|>\n<|im_start|>user\n"+s+"<|im_end|>\n<|im_start|>assistant\n" {
		panic("invalid Qwen chat round trip")
	}
	return ids
}

// All tokenizer tables are built from the verified tokenizer.json.
// The Pi needs neither JSON parsing nor a heap. Merges are sorted by
// (left,right), independently of their priority.
func (q *Tokenizer) Tables(out string) error {
	store := func(name string, b []byte) error { return os.WriteFile(filepath.Join(out, name+".bin"), b, 0644) }
	var vocab, offsets, singles, pairs, kinds bytes.Buffer
	put := func(b *bytes.Buffer, x int) { b.Write(LE.AppendUint32(nil, uint32(x))) }
	for i := 0; i < 256; i++ {
		put(&singles, q.pieces[string(q.byteRune[i])])
	}
	for i := 0; i < len(q.text); i++ {
		s, ok := q.text[i]
		if !ok || len(s) == 0 || len(s) > 256 {
			return fmt.Errorf("invalid vocabulary at %d", i)
		}
		put(&offsets, vocab.Len())
		vocab.WriteString(s)
	}
	put(&offsets, vocab.Len())
	type pair struct{ left, right, rank, result int }
	merges := make([]pair, 0, len(q.ranks))
	for s, rank := range q.ranks {
		left, right, _ := strings.Cut(s, " ")
		a, ok := q.pieces[left]
		b, ok2 := q.pieces[right]
		c, ok3 := q.pieces[left+right]
		if !ok || !ok2 || !ok3 {
			return fmt.Errorf("invalid merge %s", s)
		}
		merges = append(merges, pair{a, b, rank, c})
	}
	slices.SortFunc(merges, func(a, b pair) int {
		if a.left != b.left {
			return a.left - b.left
		}
		return a.right - b.right
	})
	for _, p := range merges {
		put(&pairs, p.left)
		put(&pairs, p.right)
		put(&pairs, p.rank)
		put(&pairs, p.result)
	}
	last := -1
	for r := rune(0); r <= unicode.MaxRune; r++ {
		t := 0
		switch {
		case unicode.IsLetter(r):
			t = 1
		case unicode.IsNumber(r):
			t = 2
		case unicode.IsSpace(r):
			t = 3
		}
		if t != last {
			put(&kinds, int(r)<<2|t)
			last = t
		}
	}
	for name, buf := range map[string]*bytes.Buffer{"vocab": &vocab, "offsets": &offsets, "bytes": &singles, "merges": &pairs, "kinds": &kinds} {
		if err := store(name, buf.Bytes()); err != nil {
			return err
		}
	}
	return nil
}
