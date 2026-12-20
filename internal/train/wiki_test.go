package train

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

type wikiCode struct {
	pixelCodec
	enc, dec map[string]string
	prefixes map[string]bool
	max      int
	table    []byte
}
type wordNode struct {
	word     string
	n        int
	children []*wordNode
}

func mustWiki(err error) {
	if err != nil {
		panic(err)
	}
}
func wikiCounts(file string, chars bool) map[string]int {
	f, e := os.Open(file)
	mustWiki(e)
	defer f.Close()
	counts := map[string]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		a, w, ok := strings.Cut(sc.Text(), "\t")
		n, e := strconv.Atoi(a)
		mustWiki(e)
		if !ok || w == "" || !utf8.ValidString(w) {
			panic("bad frequency")
		}
		if chars {
			for _, r := range w {
				counts[string(r)] += n
			}
		} else {
			counts[w] += n
		}
	}
	mustWiki(sc.Err())
	return counts
}
func wikiDict(mode, alpha string, counts map[string]int) wikiCode {
	c := wikiCode{pixelCodec: codec("B", ""), enc: map[string]string{}, dec: map[string]string{}, prefixes: map[string]bool{}}
	mode = strings.ToUpper(mode)
	if mode == "A" {
		c.pixelCodec = codec("A", alpha)
		c.table = []byte(alpha)
		return c
	}
	if mode == "B" {
		return c
	}
	nodes := make([]*wordNode, 0, len(counts))
	for w, n := range counts {
		nodes = append(nodes, &wordNode{w, n, nil})
	}
	sort.Slice(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.n == b.n {
			return a.word < b.word
		}
		return a.n > b.n
	})
	limit := 16512
	if mode == "E" {
		limit = 128
	}
	limit = min(limit, len(nodes))
	esc := 1
	for _, v := range nodes[limit:] {
		esc += v.n * utf8.RuneCountInString(v.word)
	}
	nodes = nodes[:limit]
	put := func(code, word string) {
		if len(word) >= 254 {
			panic("long entry")
		}
		c.enc[word] = code
		c.dec[code] = word
		c.max = max(c.max, len(word))
		for i := 1; i < len(code); i++ {
			c.prefixes[code[:i]] = true
		}
		c.table = append(c.table, byte(len(word)))
		c.table = append(c.table, word...)
	}
	if mode != "G" {
		for i, v := range nodes {
			if i < 128 {
				put(string([]byte{byte(i)}), v.word)
			} else {
				k := i - 128
				put(string([]byte{128 + byte(k/256), byte(k)}), v.word)
			}
		}
		put("\xff", "")
		return c
	}
	// One byte per tree edge. Pad to 1 mod 255 leaves for a full tree.
	nodes = append(nodes, &wordNode{n: esc})
	for (len(nodes)-1)%255 != 0 {
		nodes = append(nodes, &wordNode{})
	}
	for len(nodes) > 1 {
		sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].n > nodes[j].n })
		j := len(nodes) - 256
		p := &wordNode{children: append([]*wordNode(nil), nodes[j:]...)}
		for _, v := range p.children {
			p.n += v.n
		}
		nodes = append(nodes[:j], p)
	}
	var walk func(*wordNode, string)
	walk = func(v *wordNode, path string) {
		if v.n == 0 {
			c.table = append(c.table, 254)
			return
		}
		if v.children == nil {
			put(path, v.word)
			return
		}
		c.table = append(c.table, 255)
		for i, b := range v.children {
			walk(b, path+string([]byte{byte(i)}))
		}
	}
	walk(nodes[0], "")
	return c
}
func wikiSymbol(i int) symbol { return symbol{i, -1, -1, -1} }
func (c wikiCode) pack(s string) []symbol {
	if c.max == 0 {
		return c.encode(s)
	}
	var z []symbol
	for len(s) > 0 {
		n := min(len(s), c.max)
		for n > 0 && c.enc[s[:n]] == "" {
			n--
		}
		code := c.enc[s[:n]]
		if n == 0 {
			_, n = utf8.DecodeRuneInString(s)
			code += s[:n]
		}
		for i := 0; i < len(code); i++ {
			z = append(z, wikiSymbol(int(code[i])))
		}
		s = s[n:]
	}
	return z
}

// Decode a single unit. An incomplete unit needs more bytes.
func (c wikiCode) unit(ids []int) (string, bool) {
	if len(ids) == 0 {
		return "", true
	}
	if ids[0] >= 256 {
		return string(c.letters[ids[0]-256]), true
	}
	var b []byte
	for _, i := range ids {
		if i > 255 {
			return "", false
		}
		b = append(b, byte(i))
	}
	if c.max != 0 {
		found := false
		for i := 1; i <= len(b); i++ {
			prefix := string(b[:i])
			if c.prefixes[prefix] {
				continue
			}
			w, ok := c.dec[prefix]
			if !ok {
				return "", false
			}
			if w != "" {
				return w, true
			}
			b = b[i:]
			found = true
			break
		}
		if !found {
			return "", true
		}
	}
	if !utf8.FullRune(b) {
		return "", true
	}
	r, n := utf8.DecodeRune(b)
	return string(r), r != utf8.RuneError || n != 1
}
func (c wikiCode) unpack(seq []symbol) string {
	var out strings.Builder
	var ids []int
	for _, z := range seq {
		ids = append(ids, z[0])
		s, ok := c.unit(ids)
		if !ok {
			panic("invalid code")
		}
		if s != "" {
			out.WriteString(s)
			ids = nil
		}
	}
	if len(ids) > 0 {
		panic("partial code")
	}
	return out.String()
}
func TestWikiRoundTrip(t *testing.T) {
	counts := map[string]int{"あ": 5000, "あい": 6000}
	for i := range 1200 {
		counts[fmt.Sprint(i)] = i + 1
	}
	for _, mode := range []string{"A", "B", "E", "F", "G"} {
		c := wikiDict(mode, "あ", counts)
		for code, w := range c.dec {
			if c.prefixes[code] || c.enc[w] != code {
				t.Fatal(mode, w)
			}
		}
		s := "あい猫あい9字🍋\x00�"
		if c.unpack(c.pack(s)) != s {
			t.Fatal(mode)
		}
	}
}
