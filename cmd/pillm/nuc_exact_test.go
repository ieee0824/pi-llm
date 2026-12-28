package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNucDraftConfig(t *testing.T) {
	for _, s := range []string{"0:50", "8:60", "3:0", "1:101", "3:05", "3", "3:50\nQUIT", "+7:55", "3:55 ", "3:55:0", "2:35:head", "1:80:", "1:80:single", "1:35:prefer\nQUIT", "1:35:blend:x", "3:50:dep-0-1", "2:50:dep-70-10-1", "2:50:dep-70-0", "2:50:dep-70-+1", "3:50:ind-70-10-101", "3:50:dep-70-10-1\nQUIT", "2:50:ind-00-1"} {
		if _, err := (nucRAM{kernel: "pi-guide-avx2-mp", draft: s}).draftCommand(); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, v := range []string{"1:35:head", "1:100:single", "1:50:prefer", "1:25:blend", "2:50:dep-0-70", "3:50:ind-90-60-30"} {
		s, err := (nucRAM{kernel: "pi-block-guide-avx2-pool4", draft: v}).draftCommand()
		if err != nil || s != "DRAFT "+strings.ReplaceAll(v, ":", " ") {
			t.Fatalf("draft %q -> %q, %v", v, s, err)
		}
	}
	if _, err := (nucRAM{kernel: "pi-avx2-mp", draft: "3:55"}).draftCommand(); err == nil {
		t.Error("draft without guide")
	}
	for _, k := range []string{"pi-guide-avx2-mp", "pi-block-guide-avx2-mp", "pi-block-guide-avx2-pool3", "pi-block-guide-avx2-pool4"} {
		ram := nucRAM{kernel: k, draft: "7:55"}
		for _, n := range []int64{309012032, 278139456, 965310528, 868837440, 1929527360, 1736671296} {
			if ok := ram.checkInitialModel(n) == nil; ok != (n == 965310528 || n == 868837440 || n == 1929527360 || n == 1736671296) {
				t.Fatal("wrong guide profile", k, n)
			}
		}
		var wire bytes.Buffer
		replies := "RAM 1\nKERNEL " + k + "\nDRAFT 7 55\nMODEL QW41 965310528 100689bc " + k + "\n"
		l := nucLink{in: bufio.NewReader(strings.NewReader(replies)), out: &wire}
		if err := ram.start(&l, io.Discard); err != nil {
			t.Fatal(err)
		}
		if wire.String() != "CAPS\nKERNEL "+k+"\nDRAFT 7 55\nSTATUS\n" {
			t.Fatal(wire.String())
		}
	}
}

// Include the runner and raw bits (including the sign of zero) at every
// position. ask() also checks input framing, progress, EOS and token bytes.
func sameNucTrace(a, b nucAnswer) error {
	if !slices.Equal(a.InputIDs, b.InputIDs) || a.Text != b.Text || a.EOS != b.EOS || len(a.Tokens) != len(b.Tokens) {
		return fmt.Errorf("different input or output %q vs %q", a.Text, b.Text)
	}
	for i, p := range a.Tokens {
		q := b.Tokens[i]
		if p.ID != q.ID || p.Runner != q.Runner || math.Float32bits(p.Logit) != math.Float32bits(q.Logit) || math.Float32bits(p.Second) != math.Float32bits(q.Second) {
			return fmt.Errorf("different top two at %d: %+v vs %+v", i, p, q)
		}
	}
	return nil
}

func checkNucExactStats(l *nucLink, a nucAnswer, mode string, layers, body int, fallback, fused, mustDraft bool) error {
	if err := l.send("STATS\n"); err != nil {
		return err
	}
	msg, err := l.read()
	if err != nil {
		return err
	}
	var p, h, c, f int
	if _, err := fmt.Sscanf(msg, "STATS %d %d %d %d", &p, &h, &c, &f); err != nil {
		return err
	}
	if f != 0 || p < h || h < 0 || (!fused && p != 0) || (mustDraft && (h == 0 || h == p)) {
		return fmt.Errorf("unexpected proposal or failure count %s", msg)
	}
	jobs := 5
	if fused {
		jobs = 4
	}
	heads := len(a.Tokens) - h
	batches := (len(a.InputIDs)-a.Reused+15)/16 + heads - 1
	if c != jobs*layers*batches+heads {
		return fmt.Errorf("dispatch count %s", msg)
	}
	if err := checkNucVectors(l, uint64(c), uint64(body*batches+151936*heads), fallback); err != nil {
		return err
	}
	fmt.Printf("mode=%s input=%d reused=%d predictions=%d %s vectors=ok\n", mode, len(a.InputIDs), a.Reused, len(a.Tokens), msg)
	return nil
}

func TestNucExactVM(t *testing.T) {
	mode := os.Getenv("NUC_EXACT_VM")
	if mode == "" {
		t.Skip("set NUC_EXACT_VM to avx2 or fallback")
	}
	if mode != "avx2" && mode != "fallback" {
		t.Fatal(mode)
	}
	t.Chdir("../..")
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Minute)
	defer cancel()
	fallback := mode == "fallback"
	vm := nucVM{lan: true, noAVX2: fallback, config: "ram " + nucGuestTCP, ram: 5120, cpus: 3, usb: true}
	path := "build/nuc/qwen-1.5b/boot/model.sfm"
	layers, body := 28, 645120
	if fallback {
		vm.ram = 2560
		path = nucModel
		layers, body = 24, 24*(1152+896+2*4864+896)
	}
	err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		if err := l.exchange("CAPS", "RAM 1"); err != nil {
			return err
		}
		if err := l.exchange("REUSE", "REUSE 1"); err != nil {
			return err
		}
		l.session = chatSession()
		if err := l.loadModel(path, os.Stdout); err != nil {
			return err
		}
		check := func(a nucAnswer, fused, mustDraft bool) error {
			return checkNucExactStats(l, a, mode, layers, body, fallback, fused, mustDraft)
		}
		if fallback {
			if err := l.setKernel("pi-block-guide-avx2-mp"); err != nil {
				return err
			}
			if err := l.exchange("DRAFT 7 55", "ERROR draft"); err != nil {
				return err
			}
			a, err := l.ask("1+1は？ 数字だけで答えて。", 2, io.Discard)
			if err != nil {
				return err
			}
			if a.Text != "2" || !a.EOS || len(a.Tokens) != 2 || a.Tokens[0].ID != 17 || a.Tokens[0].Runner != 16 || a.Tokens[1].ID != 151645 || a.Tokens[1].Runner != 10 {
				return fmt.Errorf("unexpected fallback %+v", a)
			}
			bits := [4]uint32{0x41637a32, 0x415d2799, 0x416d9fb2, 0x414e9b68}
			for i, p := range a.Tokens {
				if math.Float32bits(p.Logit) != bits[2*i] || math.Float32bits(p.Second) != bits[2*i+1] {
					return fmt.Errorf("different SSE2 bits at %d", i)
				}
			}
			if err := check(a, true, false); err != nil {
				return err
			}
			return l.exchange("QUIT", "BYE")
		}
		const prompt = "Python 3: implement def offsetpulse_287(x, y) returning x - y. Code only."
		var base nucAnswer
		var reference string
		for i, k := range []string{"pi-avx2-mp", "pi-block-guide-avx2-mp", "pi-guide-avx2-mp"} {
			if err := l.setKernel(k); err != nil {
				return err
			}
			if i > 0 {
				if err := l.exchange("DRAFT 8 55", "ERROR draft"); err != nil {
					return err
				}
				if err := l.exchange("DRAFT 7 35", "DRAFT 7 35"); err != nil {
					return err
				}
			}
			// Capture the full protocol, including raw UTF-8 fragments and
			// all progress lines even when sent in a single TCP write.
			var raw bytes.Buffer
			trace := l.trace
			l.trace = &raw
			if trace != nil {
				l.trace = io.MultiWriter(trace, &raw)
			}
			a, err := l.ask(prompt, 24, io.Discard)
			l.trace = trace
			if err != nil {
				return err
			}
			if a.Reused != 0 || len(a.Tokens) < 12 {
				return fmt.Errorf("unexpected answer %+v", a)
			}
			if i == 0 {
				base = a
				reference = raw.String()
			} else if err := sameNucTrace(base, a); err != nil {
				return err
			} else if raw.String() != reference {
				return fmt.Errorf("different wire bytes for %s", k)
			}
			if err := check(a, i > 0, i > 0); err != nil {
				return err
			}
			if i == 1 {
				// Recompute the last prompt position and stop inside a possible copied span.
				limited, err := l.ask(prompt, 11, io.Discard)
				if err != nil {
					return err
				}
				if limited.Reused != len(a.InputIDs)-1 || limited.EOS || !slices.Equal(limited.Tokens, a.Tokens[:11]) {
					return fmt.Errorf("bad prefix or limit %+v", limited)
				}
				if err := check(limited, true, false); err != nil {
					return err
				}
			}
		}
		fmt.Printf("verified identical input, bytes, both logits and ids at all %d positions\n", len(base.Tokens))
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}
