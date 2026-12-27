package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// One EFI boot: a QW41 upload, a real code completion, then a 1.5B
// round-trip. Both layouts must yield identical top-two scores and bytes.
func TestNucCoder3VM(t *testing.T) {
	mode := os.Getenv("NUC_CODER3_TEST")
	if mode == "" {
		t.Skip("set NUC_CODER3_TEST to plain or guide")
	}
	if mode != "guide" && mode != "plain" {
		t.Fatal(mode)
	}
	t.Chdir("../..")
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Minute)
	defer cancel()
	vm := nucVM{lan: true, config: "ram " + nucGuestTCP, ram: 9216, cpus: 3, usb: true}
	const profile = "MODEL QW41 1929527360 1ef377ed "
	const small = "MODEL QW41 965310528 100689bc "
	const plain = "pi-avx2-mp"
	const guide = "pi-block-guide-avx2-mp"
	const block = "pi-block-avx2-mp"
	const prompt = "Write Python function inc(x) that returns x+1. Code only."
	const body = 36 * (2560 + 2048 + 2*11008 + 2048)
	alternate := block
	if mode == "guide" {
		alternate = guide
	}
	err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		for _, p := range [][2]string{{"CAPS", "RAM 1"}, {"REUSE", "REUSE 1"}, {"LOAD 1929527359 00000000", "ERROR length"}} {
			if err := l.exchange(p[0], p[1]); err != nil {
				return err
			}
		}
		l.session = chatSession()
		if err := l.loadModel("build/nuc/qwen-3b/boot/model.sfm", os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("KERNEL pi-trio-avx2-mp", "ERROR kernel"); err != nil {
			return err
		}
		if mode == "plain" {
			if err := l.exchange("KERNEL "+guide, "ERROR kernel"); err != nil {
				return err
			}
		}
		var baseline nucAnswer
		var wire string
		for i, k := range []string{plain, alternate} {
			if err := l.setKernel(k); err != nil {
				return err
			}
			if err := l.exchange("STATUS", profile+k); err != nil {
				return err
			}
			if k == guide {
				if err := l.exchange("DRAFT 1 35", "DRAFT 1 35"); err != nil {
					return err
				}
			}
			prev := l.trace
			var buf bytes.Buffer
			l.trace = io.MultiWriter(prev, &buf)
			a, err := l.ask(prompt, 32, io.Discard)
			l.trace = prev
			if err != nil {
				return err
			}
			if a.Reused != 0 || !a.EOS || len(a.Tokens) < 8 || !strings.Contains(a.Text, "def inc(x)") || !strings.Contains(strings.ReplaceAll(a.Text, " ", ""), "returnx+1") {
				return fmt.Errorf("unexpected 3B code %q, EOS=%t prefix=%d", a.Text, a.EOS, a.Reused)
			}
			if i == 0 {
				baseline, wire = a, buf.String()
			} else {
				if err := sameNucTrace(baseline, a); err != nil {
					return err
				}
				if buf.String() != wire {
					return fmt.Errorf("3B wire mismatch")
				}
			}
			if err := checkNucExactStats(l, a, k, 36, body, false, i > 0, false); err != nil {
				return err
			}
		}
		limited, err := l.ask(prompt, 4, io.Discard)
		if err != nil {
			return err
		}
		if limited.Reused != len(baseline.InputIDs)-1 || limited.EOS || !slices.Equal(limited.Tokens, baseline.Tokens[:4]) {
			return fmt.Errorf("3B prefix or limit mismatch")
		}
		if err := checkNucExactStats(l, limited, alternate, 36, body, false, true, false); err != nil {
			return err
		}
		if err := l.loadModel("build/nuc/qwen-1.5b/boot/model.sfm", os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("STATUS", small+alternate); err != nil {
			return err
		}
		const mathPrompt = "1+1は？ 数字だけで答えて。"
		for i := range 2 {
			layers, rows := 28, 645120
			if i == 1 {
				if err := l.exchange("SWAP", profile+alternate); err != nil {
					return err
				}
				layers, rows = 36, body
			}
			a, err := l.ask(mathPrompt, 2, io.Discard)
			if err != nil {
				return err
			}
			if a.Reused != 0 || !a.EOS || a.Text != "2" || len(a.Tokens) != 2 || a.Tokens[0].ID != 17 || a.Tokens[1].ID != 151645 {
				return fmt.Errorf("profile %d failed after load or swap: %+v", i, a)
			}
			if err := checkNucExactStats(l, a, alternate, layers, rows, false, true, false); err != nil {
				return err
			}
		}
		fmt.Printf("3B %s exact predictions=%d, prefix, 1.5B and 3B swap verified\n", mode, len(baseline.Tokens))
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}
