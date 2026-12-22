package prepare

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

// CompressionBook comes from the separate long-form experiment. Only ZIPs
// matching the recorded SHA are used to regenerate the fixed evaluation set.
type CompressionBook struct {
	ID, Name, Author, URL, SHA256 string
	Split                         string
	Chars                         int
}

type CompressionCases struct {
	Test, Calibration []byte
	Starts            []int
	Unknown           int
}

func readJSON(path string, value any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}

func compressionVocab() (map[string]int, error) {
	var v []string
	if err := readJSON("ja/hundred/tokens.json", &v); err != nil {
		return nil, err
	}
	if len(v) != 8189 {
		return nil, fmt.Errorf("wrong hundred vocabulary")
	}
	return lookup(v), nil
}

// HundredPrompt uses the original tokenizer and reserves one slot for BOS.
func HundredPrompt(s string) ([]byte, error) {
	ids, err := compressionVocab()
	if err != nil {
		return nil, err
	}
	tokens := encode(s, ids, 2, 0)
	if len(tokens) == 0 || len(tokens) > 63 || slices.Contains(tokens, 0) {
		return nil, fmt.Errorf("need 1..63 known tokens: %q", s)
	}
	row := make([]int, 64)
	row[0] = 1
	copy(row[1:], tokens)
	return appendIDs(nil, row), nil
}

func BuildCompressionCases(books []CompressionBook, library string) (CompressionCases, error) {
	var result CompressionCases
	ids, err := compressionVocab()
	if err != nil {
		return result, err
	}
	var orig []struct{ ID, Title, Author string }
	if err = readJSON("ja/hundred/manifest.json", &orig); err != nil {
		return result, err
	}
	oldID, oldTitle, oldAuthor := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, b := range orig {
		oldID[b.ID] = true
		oldTitle[b.Title] = true
		oldAuthor[b.Author] = true
	}
	var data [][]int
	if err = readJSON(root+"hundred/dataset.json", &data); err != nil {
		return result, err
	}
	if len(data) != 52736 {
		return result, fmt.Errorf("expected 52736 source rows")
	}
	used := make(map[string]bool, len(data))
	for i, r := range data {
		if len(r) != 65 || r[0] != 1 {
			return result, fmt.Errorf("bad training row %d", i)
		}
		row := appendIDs(nil, r[:64])
		used[string(row)] = true
		if i >= 256 && len(result.Calibration) < 16*128 && r[63] >= 3 {
			result.Calibration = append(result.Calibration, row...)
		}
	}
	authors := map[string]bool{}
	for _, b := range books {
		if !bookID.MatchString(b.ID) || b.Split != "holdout" || oldID[b.ID] || oldTitle[b.Name] || oldAuthor[b.Author] {
			return result, fmt.Errorf("overlap or wrong split %s", b.ID)
		}
		oldID[b.ID] = true
		authors[b.Author] = true
		raw, e := os.ReadFile(library + "/" + b.ID + ".zip")
		if e != nil {
			return result, e
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != b.SHA256 {
			return result, fmt.Errorf("ZIP hash %s", b.ID)
		}
		text, e := extract(raw)
		if e != nil {
			return result, e
		}
		seq := encode(strings.ReplaceAll(text, "\n", ""), ids, 2, 3)
		if len(seq) < 4*63 {
			return result, fmt.Errorf("short book %s", b.ID)
		}
		for i := range 4 {
			start := (2*i+1)*len(seq)/8 - 31
			targets := seq[start : start+63]
			row := appendIDs([]byte{1, 0}, targets)
			if used[string(row)] {
				return result, fmt.Errorf("duplicate window %s at %d", b.ID, start)
			}
			used[string(row)] = true
			result.Starts = append(result.Starts, start)
			result.Test = append(result.Test, row...)
			for _, t := range targets {
				if t == 3 {
					result.Unknown++
				}
			}
		}
	}
	if len(authors) != 12 || len(books) != 31 || len(result.Calibration) != 16*128 {
		return result, fmt.Errorf("incomplete split")
	}
	return result, nil
}
