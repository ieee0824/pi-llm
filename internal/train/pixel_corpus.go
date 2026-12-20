package train

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

func pixelCorpus() (string, []string, []string, error) {
	const root = "build/prepare/hundred/"
	var books []struct {
		ID, Split   string
		Start, Used int
	}
	data, err := os.ReadFile(root + "manifest.json")
	if err != nil {
		return "", nil, nil, err
	}
	if err = json.Unmarshal(data, &books); err != nil {
		return "", nil, nil, err
	}
	counts := map[rune]int{}
	var alphabet []rune
	var sets [2][][]rune
	seen := map[string]bool{}
	for _, book := range books {
		if !validBookID(book.ID) || seen[book.ID] {
			return "", nil, nil, fmt.Errorf("invalid or duplicate book ID %q", book.ID)
		}
		seen[book.ID] = true
		b, err := os.ReadFile(root + "books/" + book.ID + ".txt")
		if err != nil {
			return "", nil, nil, err
		}
		if !utf8.Valid(b) {
			return "", nil, nil, fmt.Errorf("bad UTF-8 for %s", book.ID)
		}
		text := []rune(strings.ReplaceAll(string(b), "\n", ""))
		if book.Split == "test" {
			sets[1] = append(sets[1], text)
			continue
		}
		if book.Split != "train" || book.Start < 0 || book.Used < 17 || book.Start > len(text)-book.Used {
			return "", nil, nil, fmt.Errorf("bad window for %s", book.ID)
		}
		text = text[book.Start : book.Start+book.Used]
		sets[0] = append(sets[0], text)
		for _, r := range text {
			if counts[r] == 0 {
				alphabet = append(alphabet, r)
			}
			counts[r]++
		}
	}
	slices.SortStableFunc(alphabet, func(a, b rune) int { return counts[b] - counts[a] })
	rng := rand.New(rand.NewPCG(20261220, 1))
	unique := map[string]bool{}
	var samples [2][]string
	for i, num := range []int{4096, 128} {
		if len(sets[i]) == 0 {
			return "", nil, nil, fmt.Errorf("missing book split")
		}
		for tries := 0; len(samples[i]) < num; tries++ {
			if tries > 100*num {
				return "", nil, nil, fmt.Errorf("not enough distinct book windows")
			}
			text := sets[i][rng.IntN(len(sets[i]))]
			if len(text) < 17 {
				continue
			}
			start := rng.IntN(len(text) - 16)
			if utf8.RuneLen(text[start]) != 3 {
				continue
			}
			window := string(text[start : start+17])
			if !unique[window] {
				unique[window] = true
				samples[i] = append(samples[i], window)
			}
		}
	}
	return string(alphabet[:min(4096, len(alphabet))]), samples[0], samples[1], nil
}

func validBookID(id string) bool {
	return len(id) > 0 && strings.Trim(id, "0123456789") == ""
}
