package main

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// One VM. Use the exact previous Pi development prompt (without inspecting
// the new confirmation set). Its first 19 steps include a rejected proposal.
func TestNucPiVM(t *testing.T) {
	checkNucPanels(t, "NUC_PI_TEST", false)
}

func TestNucTrioVM(t *testing.T) {
	checkNucPanels(t, "NUC_TRIO_TEST", true)
}

func TestNucAVX2VM(t *testing.T) {
	checkNucPanels(t, "NUC_AVX_TEST", true)
}

func TestNucNoAVX2VM(t *testing.T) {
	checkNucPanels(t, "NUC_AVX_OFF_TEST", true)
}

func checkNucVectors(l *nucLink, calls, rows uint64, fallback bool) error {
	got, err := l.vectorStats()
	if err != nil {
		return err
	}
	want := [5]uint64{2 * calls, 2 * calls, 2 * calls, 0, rows}
	if fallback {
		want = [5]uint64{0, 0, 0, 2 * calls, 0}
	}
	if got != want {
		return fmt.Errorf("per-AP vector counters %+v, want %+v", got, want)
	}
	return nil
}

func checkNucPanels(t *testing.T, env string, trio bool) {
	t.Helper()
	compact := os.Getenv(env)
	if compact == "" {
		t.Skipf("set %s to the packed QW4B file", env)
	}
	t.Chdir("../..")
	questions, err := os.ReadFile("experiments/2026-12-25-qwen-5tps/holdout.txt")
	if err != nil {
		t.Fatal(err)
	}
	prompt, _, _ := strings.Cut(string(questions), "\n")
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Minute)
	defer cancel()
	noAVX := env == "NUC_AVX_OFF_TEST"
	avx := noAVX || env == "NUC_AVX_TEST"
	vm := nucVM{lan: true, noAVX2: noAVX, config: "ram " + nucGuestTCP, ram: 2560, cpus: 3, usb: true}
	err = vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		if err := l.exchange("CAPS", "RAM 1"); err != nil {
			return err
		}
		if err := l.loadModel(nucModel, os.Stdout); err != nil {
			return err
		}
		// Compare both winners and scores with the independent x64 host run.
		short := func(kernel string, bits [4]uint32, stats string) error {
			if err := l.setKernel(kernel); err != nil {
				return err
			}
			a, err := l.ask("1+1は？ 数字だけで答えて。", 2, io.Discard)
			if err != nil {
				return err
			}
			if a.Text != "2" || !a.EOS || len(a.Tokens) != 2 || a.Tokens[0].ID != 17 || a.Tokens[0].Runner != 16 || a.Tokens[1].ID != 151645 || a.Tokens[1].Runner != 10 {
				return fmt.Errorf("unexpected %s result %+v", kernel, a)
			}
			for i, p := range a.Tokens {
				if math.Float32bits(p.Logit) != bits[i*2] || math.Float32bits(p.Second) != bits[i*2+1] {
					return fmt.Errorf("different x64 scores for %s, step %d", kernel, i)
				}
			}
			return l.exchange("STATS", stats)
		}
		base, parallel, draft := "pi", "pi-mp", "pi-twin"
		if trio {
			base, parallel, draft = "pi-byte-ffn", "pi-wide-mp", "pi-trio-wide"
		}
		orig := [4]uint32{0x41637a32, 0x415d2799, 0x416d9fb2, 0x414e9b68}
		if avx {
			base, parallel, draft = "pi-wide", "pi-avx2-mp", "pi-trio-avx2-mp"
		} else if err := short(base, orig, "STATS 0 0 0 0"); err != nil {
			return err
		}
		if err := short(parallel, orig, "STATS 0 0 482 0"); err != nil {
			return err
		}
		// Each batch processes all 24 layers. Only the last prefill
		// batch and subsequent decode batches project to vocabulary.
		const layerRows = 24 * (1152 + 896 + 2*4864 + 896)
		const headRows = 151936
		const shortRows = 4*layerRows + 2*headRows
		if avx {
			if err := checkNucVectors(l, 482, shortRows, noAVX); err != nil {
				return err
			}
			if noAVX {
				return l.exchange("QUIT", "BYE")
			}
		}
		if err := l.setKernel(base); err != nil {
			return err
		}
		first, err := l.ask(prompt, 19, io.Discard)
		if err != nil {
			return err
		}
		if avx {
			// Selecting SSE2 after AVX2 must clear the previous counters.
			if err := checkNucVectors(l, 0, 0, false); err != nil {
				return err
			}
		}
		if err := l.setKernel(draft); err != nil {
			return err
		}
		second, err := l.ask(prompt, 19, io.Discard)
		if err != nil {
			return err
		}
		if len(first.Tokens) != 19 || !reflect.DeepEqual(first, second) {
			return fmt.Errorf("proposal mismatch")
		}
		// Six accepted proposals and a rejection before the last token.
		if avx {
			if err := l.exchange("STATS", "STATS 7 6 1933 0"); err != nil {
				return err
			}
			// Four prefill batches and 18-6 decode batches.
			if err := checkNucVectors(l, 1933, 16*layerRows+13*headRows, false); err != nil {
				return err
			}
		} else if err := l.exchange("STATS", "STATS 7 6 0 0"); err != nil {
			return err
		}
		if err := l.loadModel(compact, os.Stdout); err != nil {
			return err
		}
		packed := [4]uint32{0x41642e45, 0x415cd59b, 0x416e02af, 0x414f170b}
		if avx {
			parallel = draft
		} else if err := short(base, packed, "STATS 0 0 0 0"); err != nil {
			return err
		}
		if trio && !avx {
			parallel = "pi-trio-wide-mp"
		}
		if err := short(parallel, packed, "STATS 0 0 482 0"); err != nil {
			return err
		}
		if avx {
			if err := checkNucVectors(l, 482, shortRows, false); err != nil {
				return err
			}
		}
		if err := l.setKernel("pi"); err != nil {
			return err
		}
		if err := l.modelStatus("SWAP", os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("STATUS", "MODEL QW41 309012032 be34a60c pi"); err != nil {
			return err
		}
		if !trio {
			if err := nucCheckReuse(l); err != nil {
				return err
			}
		}
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}

func nucCheckReuse(l *nucLink) error {
	data, err := os.ReadFile("experiments/2026-12-25-qwen-end-to-end/suffix.txt")
	if err != nil {
		return err
	}
	questions := strings.Split(strings.TrimSpace(string(data)), "\n")
	var baseline [2]nucAnswer
	if len(questions) != len(baseline) {
		return fmt.Errorf("need two suffix prompts")
	}
	for i, q := range questions {
		baseline[i], err = l.ask(q, 3, io.Discard)
		if err != nil {
			return err
		}
	}
	if baseline[0].Text == baseline[1].Text {
		return fmt.Errorf("suffixes did not distinguish answers")
	}
	if err := l.exchange("REUSE", "REUSE 1"); err != nil {
		return err
	}
	l.session = chatSession()
	for i, index := range []int{0, 1, 1, 1} {
		if i == 3 {
			l.session = chatSession()
		}
		got, err := l.ask(questions[index], 3, io.Discard)
		if err != nil {
			return err
		}
		n := got.Reused
		if (i == 0 || i == 3) && n != 0 || i == 1 && (n <= 24 || n >= len(got.InputIDs)-1) || i == 2 && n != len(got.InputIDs)-1 {
			return fmt.Errorf("bad prefix length on request %d: %d", i, n)
		}
		got.Reused = 0
		if !reflect.DeepEqual(got, baseline[index]) {
			return fmt.Errorf("different output with prefix, prompt %d", index)
		}
	}
	// Resetting the kernel must invalidate KV even if the session stays open.
	if err := l.setKernel("pi"); err != nil {
		return err
	}
	fresh, err := l.ask(questions[1], 3, io.Discard)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(fresh, baseline[1]) {
		return fmt.Errorf("kernel switch retained a prefix or changed the answer")
	}
	// Deliberately keep the session and identical input after replacing
	// all weights. The host must observe a complete new prefill.
	if err := l.modelStatus("SWAP", os.Stdout); err != nil {
		return err
	}
	got, err := l.ask(questions[1], 3, io.Discard)
	if err != nil {
		return err
	}
	if got.Reused != 0 {
		return fmt.Errorf("reused old model's prefix")
	}
	return l.modelStatus("SWAP", os.Stdout)
}
