package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestLanguageBoard only sends fresh, independent requests to the verified
// running image. It never changes the model, boot image or persistent storage.
func TestLanguageBoard(t *testing.T) {
	if os.Getenv("SARA_LANGUAGE_BOARD") != "1" {
		t.Skip("requires the current K8V7 Pi image in RAM")
	}
	withCheckedKVBoard(t, devKVFastPiKernelPath, func(d *device) {
		raw, err := os.ReadFile("experiments/2026-12-24-sarashina-language-board/prompts.tsv")
		if err != nil {
			t.Fatal(err)
		}
		prompts := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(prompts) != 6 {
			t.Fatal("expected six bilingual prompts")
		}
		for pass := 0; pass < 2; pass++ {
			for j := 0; j < 2*len(prompts); j++ {
				k := j
				if pass == 1 {
					k = 2*len(prompts) - j - 1
				}
				pair := k / 2
				lang := (k + pair) % 2
				cols := strings.Split(prompts[pair], "\t")
				if len(cols) != 4 || cols[0] != strconv.Itoa(pair+1) {
					t.Fatal("invalid prompt row")
				}
				n, err := strconv.Atoi(cols[1])
				if err != nil || n < 4 || n > 64 {
					t.Fatal("bad input length")
				}
				prompt := cols[2+lang]
				if strings.ContainsAny(prompt, "\r\n\x00") || prompt == "" {
					t.Fatal("bad prompt")
				}
				fmt.Printf("LANG pass=%d pair=%d lang=%s n=%d %q\n", pass+1, pair+1, []string{"ja", "en"}[lang], n, prompt)
				frame := fmt.Sprintf(":~@%sY24 %s\n", chatSession(), prompt)
				r, err := d.saraGenerateWindow(frame, os.Stdout, true, saraKV2048)
				if err != nil {
					t.Fatal(err)
				}
				if len(r.inputs) != n || r.reused != 0 || len(r.ids) != len(r.profiles) ||
					len(r.ids) > 24 || r.flags&15 != 0 || r.boostError != 0 {
					t.Fatal("unexpected request, cache, clock, or response")
				}
				for _, p := range r.profiles {
					if p["cpu"] != 0 || p["calls"] != 265 || p["gate_jobs"] != 24 {
						t.Fatal("unexpected projection or activation path")
					}
				}
			}
		}
	})
}
