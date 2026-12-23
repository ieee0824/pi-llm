package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func TestChatReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const ready = "Pi-LLM ready sara-dev3 ready 96b9bf49\n" + devTestInfo + "\nDEV caps H 1 1c000000 sfm2\n"
		const inspect = "!:dev info\n:dev caps\n"
		var sent, out bytes.Buffer
		count := 0
		open := func(run func(*device) error) error {
			count++
			switch count {
			case 1, 4:
				return errPiAbsent
			case 2:
				return syscall.ENXIO
			case 3:
				// The prompt went out but the response never finished.
				return run(&device{&sent, bufio.NewReader(strings.NewReader(ready + "pi-llm / sarashina2.2 SFM2\n"))})
			case 5:
				return run(&device{&sent, bufio.NewReader(strings.NewReader(ready + fmt.Sprintf(devTestCatResponse, "H")))})
			default:
				t.Fatal("unexpected extra attempt")
				return nil
			}
		}
		input := strings.NewReader("/length 1\n犬\n猫\n/quit\n")
		err := devTalk([]string{"chat", "--keep-open", "--length", "256"}, input, &out, reconnectChat(open, &out))
		want := inspect + ":H1 犬\n" + inspect + ":H1 猫\n"
		if err != nil || count != 5 || sent.String() != want || !strings.Contains(out.String(), "猫\nfirst") ||
			strings.Count(out.String(), "再送しません") != 1 || strings.Count(out.String(), "1行ずつ") != 1 {
			t.Fatalf("err=%v count=%d sent=%q output=%q", err, count, sent.String(), out.String())
		}
	})
}

func TestChatReconnectDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var out bytes.Buffer
		n := 0
		err := reconnectChat(func(func(*device) error) error {
			n++
			return errPiAbsent
		}, &out)(nil)
		if n != 31 || time.Since(start) != 30*time.Second || !errors.Is(err, errPiAbsent) || strings.Count(out.String(), "最大30秒") != 1 {
			t.Fatal(n, time.Since(start), err, out.String())
		}
	})
}

func TestChatDoesNotReopenOnOtherErrors(t *testing.T) {
	for _, tc := range []struct {
		opened bool
		err    error
	}{
		{false, syscall.EACCES}, {false, errors.New("multiple matches")},
		{true, io.EOF}, // RAM update or scanner EOF, not a prompt error
		{true, syscall.EIO}, {true, os.ErrDeadlineExceeded}, {true, errors.New("invalid firmware")},
	} {
		n := 0
		err := reconnectChat(func(run func(*device) error) error {
			n++
			if n > 1 {
				t.Fatal("unexpected retry", tc)
			}
			if tc.opened {
				return run(&device{})
			}
			return tc.err
		}, io.Discard)(func(*device) error { return tc.err })
		if !errors.Is(err, tc.err) {
			t.Fatal(tc, err)
		}
	}
}

func TestRAMChatCommands(t *testing.T) {
	const input = "/status\n/plan\n猫\n/reload --fresh\n/length 7\n/reload\n犬\n/quit\n"
	for _, tc := range []struct{ flags, extra string }{
		{"--ram", ""}, {"--reuse --delta --ram", " --delta"},
	} {
		o, err := chatOptions(strings.Fields(tc.flags))
		if err != nil {
			t.Fatal(err)
		}
		var seen []string
		var out bytes.Buffer
		err = devChatLoop(strings.NewReader(input), &out, o.limit,
			func(q string) error { seen = append(seen, q); return nil },
			func(cmd string) error { seen = append(seen, strings.Join(o.updateArgs(cmd), " ")); return nil })
		want := []string{"status", "plan --if-changed" + tc.extra, ":24 猫\n", "run --if-changed" + tc.extra, ":7 犬\n"}
		if err != nil || !slices.Equal(seen, want) || !strings.Contains(out.String(), "操作名だけ") {
			t.Fatal(seen, err, out.String())
		}
	}
}

func TestChatControlIsolation(t *testing.T) {
	// A plain chat or local simulation must never perform a USB update.
	const controls = "/plan\n/status\n/reload\n"
	noPrompt := func(s string) error { t.Fatal(s); return nil }
	if err := devChat(strings.NewReader(controls), io.Discard, 6, noPrompt); err != nil {
		t.Fatal(err)
	}
	// Don't send further prompts after an interrupted reload.
	err := devChatLoop(strings.NewReader("/reload\n猫\n"), io.Discard, 6, noPrompt, func(s string) error { return io.ErrClosedPipe })
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func TestDevChatConnectionLifetime(t *testing.T) {
	t.Chdir(t.TempDir())
	model := []byte("SFM2\x64example")
	k := devTestImage(t, model)
	boot := filepath.Dir(devKernelPath)
	if err := os.MkdirAll(boot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(devKernelPath, k.data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(boot, "model.sfm"), model, 0600); err != nil {
		t.Fatal(err)
	}
	info := fmt.Sprintf("Pi-LLM ready sara-dev3 ready %08x\nDEV info ram %08x %08x %08x 1 idle 00000000 00000000 00000000 00000000\nDEV caps H 1 1c000000 sfm2\n",
		k.model.crc, k.id.crc, k.model.size, k.model.crc)
	response := info + fmt.Sprintf(devTestCatResponse, "H")
	const control = "/status\n/plan\n/reload\n"
	const prompts = "猫\n猫\n/quit\n"
	const inspect = "!:dev info\n:dev caps\n"
	for _, tc := range []struct {
		args, input              string
		controls, prompts, opens int
	}{
		{"chat --ram --length 1", control + prompts, 4, 2, 6},
		{"chat --ram --length 1 --keep-open", control + prompts, 4, 2, 1},
		{"chat --keep-open --length 1", prompts, 0, 2, 1},
		{"ask --ram --length 1 猫", "", 1, 1, 1},
	} {
		reader := bufio.NewReader(strings.NewReader(strings.Repeat(info, tc.controls) + strings.Repeat(response, tc.prompts)))
		var sent, out bytes.Buffer
		opens := 0
		open := func(fn func(*device) error) error {
			opens++
			return fn(&device{&sent, reader})
		}
		err := devTalk(strings.Fields(tc.args), strings.NewReader(tc.input), &out, open)
		want := strings.Repeat(inspect, tc.controls) + strings.Repeat(inspect+":H1 猫\n", tc.prompts)
		if err != nil || opens != tc.opens || sent.String() != want || strings.Count(out.String(), "猫\nfirst") != tc.prompts {
			t.Fatalf("%s: %v opens=%d %q %q", tc.args, err, opens, sent.String(), out.String())
		}
	}
}

func TestRAMChatReconnectDoesNotRepeatUpdate(t *testing.T) {
	t.Chdir(t.TempDir())
	model := []byte("SFM2\x64example")
	k := devTestImage(t, model)
	boot := filepath.Dir(devKernelPath)
	if err := os.MkdirAll(boot, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(devKernelPath, k.data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(boot, "model.sfm"), model, 0600); err != nil {
		t.Fatal(err)
	}
	info := fmt.Sprintf("Pi-LLM ready sara-dev3 ready %08x\nDEV info ram %08x %08x %08x 1 idle 00000000 00000000 00000000 00000000\nDEV caps H 1 1c000000 sfm2\n",
		k.model.crc, k.id.crc, k.model.size, k.model.crc)
	synctest.Test(t, func(t *testing.T) {
		for _, tc := range []struct {
			input, reply string
			reopen       bool
		}{
			{"猫\n/quit\n", info + info, true},
			{"猫\n/quit\n", "", false},            // startup failed
			{"/reload\n猫\n/quit\n", info, false}, // reload failed
		} {
			var sent, out bytes.Buffer
			opens := 0
			open := func(run func(*device) error) error {
				opens++
				if opens == 1 {
					return run(&device{&sent, bufio.NewReader(strings.NewReader(tc.reply))})
				}
				if !tc.reopen || opens > 2 {
					t.Fatal("unsafe retry", tc)
				}
				var after bytes.Buffer
				err := run(&device{&after, bufio.NewReader(strings.NewReader(""))})
				if after.Len() != 0 {
					t.Fatal("unexpected transfer on reconnect", after.String())
				}
				return err
			}
			err := devTalk([]string{"chat", "--keep-open", "--ram"}, strings.NewReader(tc.input), &out, reconnectChat(open, &out))
			if tc.reopen && (opens != 2 || err != nil || !strings.Contains(out.String(), "RAMは自動更新していません")) ||
				!tc.reopen && (opens != 1 || !errors.Is(err, io.EOF)) {
				t.Fatal(tc, opens, err, out.String())
			}
		}
	})
}

func TestDevChatInvalidBeforeOpen(t *testing.T) {
	for _, line := range []string{"chat --keep-open --keep-open", "chat --keep-open --delta", "ask --ram --keep-open", "chat --ram --keep-open --length 0"} {
		err := devTalk(strings.Fields(line), strings.NewReader(""), io.Discard, func(func(*device) error) error {
			t.Fatal("opened on invalid flags", line)
			return nil
		})
		if err == nil {
			t.Fatal(line)
		}
	}
}

func TestDevChatBuildFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range []string{"chat --keep-open --ram", "ask --ram 猫"} {
		err := devTalk(strings.Fields(args), strings.NewReader(""), io.Discard, func(func(*device) error) error {
			t.Fatal("missing kernel must not open a device")
			return nil
		})
		var build devBuildError
		if !errors.As(err, &build) || !errors.Is(err, os.ErrNotExist) {
			t.Fatal(args, err)
		}
	}
	var ask, changes int
	var out bytes.Buffer
	err := devChatLoop(strings.NewReader("/reload\n猫\n/plan\n犬\n/quit\n"), &out, 6,
		func(string) error { ask++; return nil },
		func(string) error { changes++; return devBuildError{os.ErrNotExist} })
	if err != nil || ask != 2 || changes != 2 || strings.Count(out.String(), "RAMは変更していません") != 2 {
		t.Fatal(err, ask, changes, out.String())
	}
}
