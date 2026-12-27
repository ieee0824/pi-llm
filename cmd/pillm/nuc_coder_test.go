package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNucCoderModels(t *testing.T) {
	for _, tc := range []struct {
		size   int64
		format string
		large  bool
	}{{309012032, "QW41", false}, {278139456, "QW4B", false}, {965310528, "QW41", true}, {868837440, "QW4B", true}, {1929527360, "QW41", true}, {1736671296, "QW4B", true}} {
		b := nucHeader(tc.size)
		if len(b) != 64 || string(b[5:9]) != tc.format || binary.LittleEndian.Uint32(b[12:]) != uint32(tc.size) || nucHeader(tc.size-1) != nil || nucHeader(tc.size+1) != nil {
			t.Fatal(tc, b)
		}
		for _, k := range strings.Split(nucKernels, "|") {
			want := !tc.large || (k != "pi-route" && !strings.HasPrefix(k, "pi-trio"))
			msg := fmt.Sprintf("MODEL %s %d 10203040 %s\n", tc.format, tc.size, k)
			l := nucLink{in: bufio.NewReader(strings.NewReader(msg)), out: io.Discard, previous: []int{1, 2, 3}}
			if err := l.modelStatus("SWAP", io.Discard); (err == nil) != want || (err == nil && len(l.previous) != 0) {
				t.Fatal(msg, err)
			}
		}
		// Truncate creates sparse fixtures. None of the tests streams a fake model.
		path := filepath.Join(t.TempDir(), "model.sfm")
		save := func() {
			t.Helper()
			if err := os.WriteFile(path, b, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, tc.size); err != nil {
				t.Fatal(err)
			}
		}
		save()
		f, n, name, err := nucOpenModel(path)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		if n != tc.size || name != tc.format {
			t.Fatal(n, name)
		}
		if tc.large {
			err = nucCommand([]string{"sim", "--model", path, "--kernel", "pi-trio-avx2-mp", "--ping"}, strings.NewReader(""), io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "0.5B") {
				t.Fatal("wrong kernel accepted", err)
			}
		}
		// A file of a permitted size still cannot supply its own dimensions.
		for _, offset := range []int{8, 16, 28, 32, 63} {
			b[offset] ^= 1
			save()
			if f, _, _, e := nucOpenModel(path); e == nil {
				f.Close()
				t.Fatal("accepted corrupt header", tc, offset)
			}
			b[offset] ^= 1
		}
	}
}

// A single boot exercises the actual EFI tokenizer, MP callbacks, AVX2 and
// TCP protocol. Reference score bits come from independent non-AVX host runs.
func TestNucCoder15VM(t *testing.T) {
	compact := os.Getenv("NUC_CODER15_TEST")
	if compact == "" {
		t.Skip("set NUC_CODER15_TEST to the 1.5B QW4B path")
	}
	t.Chdir("../..")
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Minute)
	defer cancel()
	vm := nucVM{lan: true, config: "ram " + nucGuestTCP, ram: 6144, cpus: 3, usb: true}
	const large = "build/nuc/qwen-1.5b/boot/model.sfm"
	const smallState = "MODEL QW41 309012032 be34a60c pi-trio-avx2-mp"
	const largeState = "MODEL QW41 965310528 100689bc pi-avx2-mp"
	const packedState = "MODEL QW4B 868837440 27c86bbd pi-avx2-mp"
	const question = "1+1は？ 数字だけで答えて。"
	err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		for _, p := range [][2]string{{"PING", "PONG"}, {"CAPS", "RAM 1"}, {"REUSE", "REUSE 1"}, {"STATUS", "MODEL none scalar"}, {"LOAD 965310527 100689bc", "ERROR length"}} {
			if err := l.exchange(p[0], p[1]); err != nil {
				return err
			}
		}
		l.session = chatSession()
		if err := l.setKernel("pi-trio-avx2-mp"); err != nil {
			return err
		}
		check := func(state string, reused int) error {
			if err := l.exchange("STATUS", state); err != nil {
				return err
			}
			a, err := l.ask(question, 2, io.Discard)
			if err != nil {
				return err
			}
			if len(a.InputIDs) != 40 || a.Reused != reused || !a.EOS || a.Text != "2" || len(a.Tokens) != 2 || a.Tokens[0].ID != 17 || a.Tokens[1].ID != 151645 || a.Tokens[0].Runner != 16 {
				return fmt.Errorf("unexpected result %+v", a)
			}
			bits := [4]uint32{0x41806cdc, 0x4171c65b, 0x41804636, 0x4151e218}
			second := 1773
			layers, rows := 28, 28*(2048+1536+2*8960+1536)
			switch state {
			case smallState:
				bits = [4]uint32{0x41637a32, 0x415d2799, 0x416d9fb2, 0x414e9b68}
				second = 10
				layers, rows = 24, 24*(1152+896+2*4864+896)
			case packedState:
				bits = [4]uint32{0x41809a08, 0x4171bc1c, 0x418046e8, 0x4151df26}
			}
			if a.Tokens[1].Runner != second {
				return fmt.Errorf("wrong EOS runner %d", a.Tokens[1].Runner)
			}
			for i, p := range a.Tokens {
				if math.Float32bits(p.Logit) != bits[2*i] || math.Float32bits(p.Second) != bits[2*i+1] {
					return fmt.Errorf("wrong scores for %s: %+v", state, p)
				}
			}
			batches := (len(a.InputIDs)-reused+15)/16 + 1
			jobs := batches*5*layers + 2
			if err := l.exchange("STATS", fmt.Sprintf("STATS 0 0 %d 0", jobs)); err != nil {
				return err
			}
			return checkNucVectors(l, uint64(jobs), uint64(batches*rows+2*151936), false)
		}
		if err := l.loadModel(nucModel, os.Stdout); err != nil {
			return err
		}
		if err := check(smallState, 0); err != nil {
			return err
		}
		if err := l.loadModel(large, os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("KERNEL pi-trio-avx2-mp", "ERROR kernel"); err != nil {
			return err
		}
		if err := check(largeState, 0); err != nil {
			return err
		}
		if err := check(largeState, 39); err != nil {
			return err
		}
		if err := l.modelStatus("SWAP", os.Stdout); err != nil {
			return err
		}
		if err := check(smallState, 0); err != nil {
			return err
		}
		if err := l.modelStatus("SWAP", os.Stdout); err != nil {
			return err
		}
		if err := check(largeState, 0); err != nil {
			return err
		}
		if err := l.loadModel(compact, os.Stdout); err != nil {
			return err
		}
		if err := check(packedState, 0); err != nil {
			return err
		}
		if err := l.modelStatus("SWAP", os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("STATUS", largeState); err != nil {
			return err
		}
		const task = "Write a Python 3 function heatband_69(c). Classify the temperature c in degrees Celsius. Return -1 if c is below 0, 0 for 0 through 39 inclusive and 1 for 40 or higher. Inputs and output are integers. Use only arithmetic, comparisons, boolean logic, conditionals, local assignments, min, max, abs and int. Give only the function, without explanation or examples."
		a, err := l.ask((nucRAM{code: true}).question(task), 128, io.Discard)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "CODE %q\n", a.Text)
		if !a.EOS || a.Reused != 0 || len(a.InputIDs) != 148 || len(a.Tokens) != 35 || a.Text != "```python\ndef heatband_69(c):\n    return -1 if c < 0 else 0 if c <= 39 else 1\n```" {
			return fmt.Errorf("unexpected code result: %q", a.Text)
		}
		const batches = 10 + 34
		const calls = batches*5*28 + 35
		if err := l.exchange("STATS", fmt.Sprintf("STATS 0 0 %d 0", calls)); err != nil {
			return err
		}
		if err := checkNucVectors(l, calls, batches*28*(2048+1536+2*8960+1536)+35*151936, false); err != nil {
			return err
		}
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNucCodeInstructions(t *testing.T) {
	for _, mode := range []nucRAM{
		{enabled: true, sim: true},
		{enabled: true, sim: true, code: true},
		{enabled: true, sim: true, instructions: "共通の規則\n/status"},
		{enabled: true, sim: true, code: true, instructions: "共通の規則\n/status"},
	} {
		var tx strings.Builder
		frame := func(q string) string {
			if mode.instructions != "" {
				q = "共通の規則\n/status\n" + q
			}
			if mode.code {
				q = nucCodePrefix + q
			}
			msg, err := qwenFrame(q, 23)
			if err != nil {
				t.Fatal(err)
			}
			return msg
		}
		l := nucLink{in: bufio.NewReader(strings.NewReader("PONG\nRAM 1\nMODEL none scalar\nERROR model\nMODEL none scalar\nERROR model\nBYE\n")), out: &tx}
		run := mode.talk(t.Context(), strings.NewReader("日本語\n/status\n/ask \"def fun(n):\\n    pass\"\n/quit\n"), io.Discard, io.Discard, "", 23, false, false)
		if err := run(&l); err != nil {
			t.Fatal(err)
		}
		want := "PING\nCAPS\nSTATUS\n" + frame("日本語") + "STATUS\n" + frame("def fun(n):\n    pass") + "QUIT\n"
		if tx.String() != want {
			t.Fatal(tx.String())
		}
	}
	for _, flags := range [][]string{
		{"sim", "--code", "--ping"},
		{"sim", "--code", "--length", "0"},
		{"sim", "--code", strings.Repeat("a", 16384)},
		{"sim", "--instructions", "x", "--info"},
		{"sim", "--instructions", strings.Repeat("a", 16383)},
		{"sim", "--instructions", "test", strings.Repeat("x", 16380)},
	} {
		if err := nucCommand(flags, strings.NewReader(""), io.Discard, io.Discard); err == nil {
			t.Fatal("accepted", flags[:2])
		}
	}
}
