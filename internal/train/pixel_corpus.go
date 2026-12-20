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
	return pixelSplit(nil)
}

// When requested, draw a fresh set after reproducing the original split.
// The extra draws cannot affect the training vocabulary or development set.
func pixelSplit(test *[]string) (string, []string, []string, error) {
	return pixelSplitAfter(test, false)
}

func pixelSplitAfter(test *[]string, fresh bool) (string, []string, []string, error) {
	skip := 0
	if fresh {
		skip = 1
	}
	return pixelWindows(test, skip, 256)
}

func pixelWindows(test *[]string, skip, count int) (string, []string, []string, error) {
	return pixelWindowsExtra(test, skip, count, nil)
}

// Draw additional training windows last to preserve every previous split.
func pixelWindowsExtra(test *[]string, skip, count int, extra *[]string) (string, []string, []string, error) {
	return pixelWindowsFollowup(test, skip, count, extra, nil, 0)
}

func pixelWindowsFollowup(test *[]string, skip, count int, extra, followup *[]string, followupCount int) (string, []string, []string, error) {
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
	train, err := drawWindows(rng, sets[0], 4096, unique, nil, false)
	if err != nil {
		return "", nil, nil, err
	}
	occupied := make([][]bool, len(sets[1]))
	for i, text := range sets[1] {
		occupied[i] = make([]bool, len(text))
	}
	valid, err := drawWindows(rng, sets[1], 128, unique, occupied, false)
	if err != nil {
		return "", nil, nil, err
	}
	if test != nil {
		for range skip {
			if _, err = drawWindows(rng, sets[1], 256, unique, occupied, true); err != nil {
				return "", nil, nil, err
			}
		}
		*test, err = drawWindows(rng, sets[1], count, unique, occupied, true)
		if err != nil {
			return "", nil, nil, err
		}
	}
	if extra != nil {
		*extra, err = drawWindows(rng, sets[0], 16384, unique, nil, false)
		if err != nil {
			return "", nil, nil, err
		}
	}
	// Select new evaluation spans only after reconstructing all previous data.
	if followup != nil {
		*followup, err = drawWindows(rng, sets[1], followupCount, unique, occupied, true)
		if err != nil {
			return "", nil, nil, err
		}
	}
	return string(alphabet[:min(4096, len(alphabet))]), train, valid, nil
}

// Keep the original sampling rule for train and development. Record all
// development spans, but enforce disjoint spans only for the fresh test.
func drawWindows(rng *rand.Rand, books [][]rune, num int, unique map[string]bool, occupied [][]bool, disjoint bool) ([]string, error) {
	if len(books) == 0 {
		return nil, fmt.Errorf("missing book split")
	}
	windows := make([]string, 0, num)
	for tries := 0; len(windows) < num; tries++ {
		if tries > 100*num {
			return nil, fmt.Errorf("not enough distinct book windows")
		}
		book := rng.IntN(len(books))
		text := books[book]
		if len(text) < 17 {
			continue
		}
		start := rng.IntN(len(text) - 16)
		if utf8.RuneLen(text[start]) != 3 {
			continue
		}
		window := string(text[start : start+17])
		if unique[window] {
			continue
		}
		if occupied != nil {
			used := occupied[book][start : start+17]
			if disjoint && slices.Contains(used, true) {
				continue
			}
			for j := range used {
				used[j] = true
			}
		}
		unique[window] = true
		windows = append(windows, window)
	}
	return windows, nil
}

func validBookID(id string) bool {
	return len(id) > 0 && strings.Trim(id, "0123456789") == ""
}
