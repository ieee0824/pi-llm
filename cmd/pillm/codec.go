package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"math"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

type vocab struct {
	pixel                              bool
	pieces                             []string
	ids                                map[string]int
	scores                             []float32
	width, limit, capacity, slot, head int
	prompt                             string
}

func vocabulary(model string) (*vocab, error) {
	v := &vocab{ids: make(map[string]int), width: 3, limit: 80, capacity: 256, slot: 4, head: 16, prompt: "むかしむかし、あるところに、"}
	switch model {
	case "pixel-a":
		b, e := os.ReadFile("build/prepare/pixel-a/alphabet.txt")
		if e != nil {
			return nil, e
		}
		if !utf8.Valid(b) || utf8.RuneCount(b) != 4096 {
			return nil, fmt.Errorf("invalid Pixel A alphabet")
		}
		v.pixel = true
		v.width, v.capacity, v.slot, v.head = 4, 4355, 5, 8
		v.prompt = "吾輩は猫である。"
		for j := range 256 {
			v.pieces = append(v.pieces, string([]byte{byte(j)}))
		}
		for _, r := range string(b) {
			v.ids[string(r)] = len(v.pieces) + 3
			v.pieces = append(v.pieces, string(r))
		}
		return v, nil
	case "en":
		b, e := os.ReadFile("build/tok512.bin")
		if e != nil {
			return nil, e
		}
		v.limit, v.capacity, v.slot, v.head = 127, 512, 9, 8
		v.prompt = os.Getenv("PROMPT")
		off := 4
		for i := range 512 {
			if off+8 > len(b) {
				return nil, fmt.Errorf("short vocabulary")
			}
			score := math.Float32frombits(binary.LittleEndian.Uint32(b[off:]))
			n := int(binary.LittleEndian.Uint32(b[off+4:]))
			off += 8
			if n > len(b)-off || n > 8 {
				return nil, fmt.Errorf("invalid piece %d", i)
			}
			piece := string(b[off : off+n])
			off += n
			if i >= 259 {
				v.ids[piece] = i
			}
			if i >= 3 && i < 259 {
				piece = string([]byte{byte(i - 3)})
			}
			v.pieces = append(v.pieces, piece)
			v.scores = append(v.scores, score)
		}
		return v, nil
	case "ja", "wm":
		file := "ja/vocab.txt"
		if model == "wm" {
			file = "ja/wm/vocab.txt"
			v.capacity = 576
			v.prompt = "ある日、小さなロボットは"
		}
		b, e := os.ReadFile(file)
		if e != nil {
			return nil, e
		}
		for _, r := range string(b) {
			v.pieces = append(v.pieces, string(r))
		}
	case "ten", "hundred", "merged":
		folder := model
		v.head = 32
		v.capacity = 4096
		v.slot = 19
		v.prompt = "ある日、小さなロボットは"
		if model != "ten" {
			folder = "hundred"
			v.capacity = 8192
			v.slot = 9
			v.width = 4
			v.prompt = "吾輩は猫である。"
		}
		b, e := os.ReadFile("ja/" + folder + "/tokens.json")
		if e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &v.pieces); e != nil {
			return nil, e
		}
		if len(v.pieces) != v.capacity-3 {
			return nil, fmt.Errorf("wrong vocabulary size")
		}
	default:
		return nil, fmt.Errorf("unknown model %q", model)
	}
	for i, p := range v.pieces {
		if p == "" || len(p) >= v.slot || v.ids[p] != 0 || i+3 >= v.capacity {
			return nil, fmt.Errorf("invalid token %q", p)
		}
		v.ids[p] = i + 3
	}
	return v, nil
}

func (v *vocab) encode(s string) ([]int, error) {
	var out []int
	if v.pixel {
		if !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return nil, fmt.Errorf("expected printable UTF-8")
		}
		for _, r := range s {
			if id := v.ids[string(r)]; id != 0 {
				out = append(out, id)
			} else {
				for _, b := range []byte(string(r)) {
					out = append(out, int(b)+3)
				}
			}
		}
	} else if v.scores != nil {
		if len(s) > 889 {
			return nil, fmt.Errorf("prompt too long")
		}
		if s != "" {
			s = " " + s
		}
		for _, r := range s {
			if r < 32 || r > 126 {
				return nil, fmt.Errorf("printable ASCII required")
			}
			t, ok := v.ids[string(r)]
			if !ok {
				t = int(r) + 3
			}
			out = append(out, t)
		}
		for {
			best, id := -1, 0
			for i := 1; i < len(out); i++ {
				t, ok := v.ids[v.pieces[out[i-1]]+v.pieces[out[i]]]
				if ok && (best < 0 || v.scores[t] > v.scores[id]) {
					best = i - 1
					id = t
				}
			}
			if best < 0 {
				break
			}
			out[best] = id
			out = slices.Delete(out, best+1, best+2)
		}
	} else {
		r := []rune(norm.NFC.String(s))
		for len(r) > 0 {
			n := min(6, len(r))
			for n > 0 && v.ids[string(r[:n])] == 0 {
				n--
			}
			if n == 0 {
				return nil, fmt.Errorf("語彙にない文字 %q", r[0])
			}
			out = append(out, v.ids[string(r[:n])])
			r = r[n:]
		}
	}
	if len(out) > v.limit || len(out) == 0 && v.scores == nil {
		return nil, fmt.Errorf("入力は1〜%dトークン", v.limit)
	}
	return out, nil
}

func wire(ids []int, width int) string {
	var b strings.Builder
	b.WriteByte(':')
	for _, id := range ids {
		fmt.Fprintf(&b, "%0*x", width, id)
	}
	return b.String() + "\n"
}
func promptFrame(model, s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("empty prompt")
	}
	v, e := vocabulary(model)
	if e != nil {
		return "", e
	}
	ids, e := v.encode(s)
	if e != nil {
		return "", e
	}
	return wire(ids, v.width), nil
}
func kinFrame(facts [][]int, q []int) (string, error) {
	if len(facts) < 1 || len(facts) > 41 || len(q) < 2 || len(q) > 42 || 3*len(facts)+1+len(q) > 127 {
		return "", fmt.Errorf("invalid frame length")
	}
	var ids []int
	for _, f := range facts {
		if len(f) != 3 || f[0] < 0 || f[0] >= 12 || f[1] < 0 || f[1] >= 12 || f[0] == f[1] || f[2] < 12 || f[2] > 14 {
			return "", fmt.Errorf("invalid fact %v", f)
		}
		ids = append(ids, f...)
	}
	ids = append(ids, 18)
	for _, i := range q[:len(q)-1] {
		if i < 12 || i > 14 {
			return "", fmt.Errorf("invalid relation")
		}
	}
	if i := q[len(q)-1]; i < 0 || i >= 12 {
		return "", fmt.Errorf("invalid subject")
	}
	ids = append(ids, q...)
	for i := range ids {
		ids[i] += 3
	}
	return wire(ids, 3), nil
}
func kinPrompt(args []string, ask string) (string, error) {
	facts, q, err := parseKin(args, ask)
	if err != nil {
		return "", err
	}
	return kinFrame(facts, q)
}
func parseKin(args []string, ask string) ([][]int, []int, error) {
	var facts [][]int
	for _, s := range args {
		f := strings.Split(s, ":")
		if len(f) != 3 {
			return nil, nil, fmt.Errorf("invalid fact %q", s)
		}
		facts = append(facts, []int{slices.Index(words, f[0]), slices.Index(words, f[2]), 12 + slices.Index(relations, f[1])})
	}
	path := strings.Split(ask, ":")
	var q []int
	for i := len(path) - 1; i > 0; i-- {
		q = append(q, 12+slices.Index(relations, path[i]))
	}
	return facts, append(q, slices.Index(words, path[0])), nil
}
