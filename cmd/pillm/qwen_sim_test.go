package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A full ARM1176 boot is intentionally opt-in. It requires the pinned
// weights and QEMU, but never opens a serial port or a card image.
func TestQwenSim(t *testing.T) {
	preset := os.Getenv("QWEN_SIM_TEST")
	if preset != "1" && preset != "tuned" {
		t.Skip("run make qwen-sim-test or qwen-tuned-sim-test for the bare-metal test")
	}
	root(t)
	timeout := 8 * time.Minute
	if preset == "tuned" {
		timeout = 12 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	const sum = "1+1は？ 数字だけで答えて。"
	const code = "Write a C function that squares an int. Code only."
	in := strings.Join([]string{"/status", "/plan", sum, "/length 4056", sum, "/length 8", code, code, "/quit", ""}, "\n")
	var out bytes.Buffer
	selection := "--qwen"
	if preset == "tuned" {
		selection = "--qwen-tuned --repeat-penalty=1.20 --repeat-ngram=4"
	}
	err := devSimSession(ctx, strings.Fields(selection+" --trace --reuse --length 4057"), strings.NewReader(in), &out)
	if err != nil {
		t.Fatalf("QEMU session: %v\n%s", err, out.String())
	}
	log := out.String()
	if preset == "tuned" {
		k, err := openDevImage(devQwenTunedPath)
		if err != nil {
			t.Fatal(err)
		}
		ready := fmt.Sprintf("QEMU ready  image=%08x model=be34a60c layout=qw41", k.id.crc)
		if strings.Count(log, ready) != 1 || strings.Count(log, "repeat_x100=120 repeat_n=4") != 3 {
			t.Errorf("wrong QEMU image or penalty setting, expected %q and three penalized responses", ready)
		}
	}
	for needle, count := range map[string]int{
		"layout=qw41": 2, "model_bytes=309012032": 2, "phase=idle": 2,

		"plan only action=keep payload_usb_estimate=0 payload_usb_max=0": 1,

		"質問を短くするか": 1, "PREFIX 0\n": 1, "PREFIX 24\n": 1, "PREFIX 40\n": 1,
		"TOKEN 1 17 ": 1, "TOKEN 2 151645 ": 1, "TOKEN 1 73594 ": 2,
		"RESULT tokens=2 ": 1, "RESULT tokens=8 ": 2, "text=\"2\"": 1,
		"text=\"```c\\n#include <stdio.h>\\n\\n\"": 2,
	} {
		if got := strings.Count(log, needle); got != count {
			t.Errorf("%q appeared %d times, want %d", needle, got, count)
		}
	}
	if t.Failed() || testing.Verbose() {
		t.Log(log)
	}
}
