//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

func fitData() []sample {
	tok := tokenizer()
	var out []sample
	for _, x := range slices.Concat(calibrate, moreCode) {
		answer := append(tok.Encode(x.Answer), 151645)
		ids := append(tok.Prompt(x.Question), answer...)
		out = append(out, sample{Kind: "qa", IDs: ids, Tail: len(answer)})
	}
	var windows []struct{ File string }
	check(json.Unmarshal(read("experiments/2026-12-24-qwen-fmatrix/windows.json"), &windows))
	names, e := exec.Command("git", "ls-tree", "-r", "--name-only", snapshot, "--", "internal", "cmd", "ja", "qpu").Output()
	check(e)
	var choices []string
	for _, f := range strings.Split(string(names), "\n") {
		if strings.HasPrefix(f, "internal/prepare/") || strings.HasPrefix(f, "cmd/qwenpack") || strings.HasPrefix(f, "ja/sarashina/src/") || strings.Contains(f, "qwen") || strings.Contains(f, "_test.go") {
			continue
		}
		if !(strings.HasSuffix(f, ".go") || strings.HasSuffix(f, ".rs") || strings.HasSuffix(f, ".md") || strings.HasSuffix(f, ".h")) {
			continue
		}
		choices = append(choices, fmt.Sprintf("%x%s", sha256.Sum256([]byte("fit:"+f)), f))
	}
	slices.Sort(choices)
	used := 0
	for _, name := range choices {
		file := name[64:]
		for _, w := range windows {
			if file == w.File {
				panic("overlap")
			}
		}
		ids := tok.Encode(string(gitFile(file)))
		if len(ids) < 192 {
			continue
		}
		pos := (len(ids) - 192) / 2
		ids = slices.Clone(ids[pos:][:192])
		out = append(out, sample{Kind: "train/" + file, IDs: ids, Tail: 128})
		used++
		if used == 64 {
			break
		}
	}
	if used != 64 {
		panic("calibration files")
	}
	return out
}
