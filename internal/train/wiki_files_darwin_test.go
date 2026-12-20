//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Independently rebuild the mapping from the serialized dictionary.
// E/F store rank-ordered length-prefixed strings and a zero-length escape.
// G stores the 256-way tree in preorder: 255 branch, 254 unused, 0 escape.
func wikiEntries(mode string, table []byte) (map[string]string, error) {
	out := map[string]string{}
	var visit func(string) error
	visit = func(path string) error {
		if len(table) == 0 || len(path) > 32 {
			return fmt.Errorf("invalid tree")
		}
		tag := int(table[0])
		table = table[1:]
		switch tag {
		case 255:
			if mode != "G" {
				return fmt.Errorf("branch in rank table")
			}
			for child := range 256 {
				if err := visit(path + string([]byte{byte(child)})); err != nil {
					return err
				}
			}
		case 254:
			if mode != "G" {
				return fmt.Errorf("padding in rank table")
			}
		default:
			if tag > len(table) || !utf8.Valid(table[:tag]) {
				return fmt.Errorf("invalid string")
			}
			w := string(table[:tag])
			table = table[tag:]
			if _, ok := out[w]; ok {
				return fmt.Errorf("duplicate entry")
			}
			out[w] = path
		}
		return nil
	}
	if mode == "G" {
		if err := visit(""); err != nil {
			return nil, err
		}
	} else {
		for i := 0; len(table) > 0; i++ {
			var code string
			switch {
			case table[0] == 0:
				code = "\xff"
			case i < 128:
				code = string([]byte{byte(i)})
			case mode == "F" && i < 16512:
				code = string([]byte{byte(128 + (i-128)/256), byte(i - 128)})
			default:
				return nil, fmt.Errorf("rank overflow")
			}
			if err := visit(code); err != nil {
				return nil, err
			}
		}
	}
	if len(table) != 0 || out[""] == "" {
		return nil, fmt.Errorf("missing escape or trailing bytes")
	}
	return out, nil
}

func TestWikiFiles(t *testing.T) {
	codes, _, windows := wikiSetup(t)
	for _, ch := range "EFGefg" {
		mode := string(ch)
		c := codes[mode]
		table, e := os.ReadFile(wikiKey(mode, 42) + ".dict")
		mustWiki(e)
		entries, e := wikiEntries(strings.ToUpper(mode), table)
		mustWiki(e)
		if !maps.Equal(entries, c.enc) {
			t.Fatal(mode)
		}
		for _, w := range windows {
			if c.unpack(c.pack(w)) != w {
				t.Fatal(w)
			}
		}
		counts := wikiCounts(wikiDir+"freq.tsv", ch >= 'a')
		words := slices.Sorted(maps.Keys(entries))
		slices.SortStableFunc(words, func(a, b string) int { return counts[b] - counts[a] })
		var text strings.Builder
		fmt.Fprintln(&text, "surface\tcount\thex")
		for _, w := range words {
			fmt.Fprintf(&text, "%q\t%d\t%X\n", w, counts[w], entries[w])
		}
		mustWiki(os.WriteFile(wikiKey(mode, 42)+".tsv", []byte(text.String()), 0644))
	}
}

func TestWikiReport(t *testing.T) {
	if os.Getenv("WIKI_RUN") == "" {
		t.Skip("WIKI_RUN required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	var results, samples strings.Builder
	fmt.Fprintln(&results, "mode,seed,params,dict_bytes,fp32_plus_dict_bytes,raw_bytes,target_symbols,bpb,train_seconds,correct_256,invalid_first_256,correct_384,invalid_sequences_32,repeats,trigrams,checkpoint_plus_dict_bytes")
	fmt.Fprintln(&samples, "mode\tseed\tprompt\tcontinuation\tvalid")
	read := func(path string) string { b, e := os.ReadFile(path); mustWiki(e); return strings.TrimSpace(string(b)) }
	for _, ch := range "ABEFGefg" {
		for seed := 42; seed <= 44; seed++ {
			mode := string(ch)
			key := wikiKey(mode, seed)
			info, e := os.Stat(key + ".safetensors")
			mustWiki(e)
			dict, e := os.Stat(key + ".dict")
			mustWiki(e)
			line := read(key + ".csv")
			if !strings.HasPrefix(line, fmt.Sprintf("%s,%d,", mode, seed)) {
				t.Fatal(key)
			}
			fmt.Fprintf(&results, "%s,%s,%d\n", line, read(key+".eval"), info.Size()+dict.Size())
			for _, s := range strings.Split(read(key+".samples"), "\n") {
				fmt.Fprintf(&samples, "%s\t%d\t%s\n", mode, seed, s)
			}
		}
	}
	mustWiki(os.WriteFile(wikiDir+"results.csv", []byte(results.String()), 0644))
	mustWiki(os.WriteFile(wikiDir+"samples.tsv", []byte(samples.String()), 0644))
}
