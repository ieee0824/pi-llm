package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestQwenOptions(t *testing.T) {
	params, window, fast, e := devWindow([]string{"--qwen", "--length", "64", "--cpu", "--trace", "--", "--qwen"})
	if e != nil || window != qwen4096 || fast {
		t.Fatal(params, window, fast, e)
	}
	p, cpu, trace, e := window.qwenFlags(params)
	if e != nil || !cpu || !trace || !slices.Equal(p, []string{"--length", "64", "--", "--qwen"}) {
		t.Fatal(p, cpu, trace, e)
	}
	for _, bad := range []string{"--kv2048 --qwen", "--qwen --kv-fast", "--qwen --qwen"} {
		if _, _, _, e := devWindow(strings.Fields(bad)); e == nil {
			t.Fatal(bad)
		}
	}
	opts, e := window.chatOptions(strings.Fields("--keep-open --reuse --ram --length 1000"))
	if e != nil || !slices.Equal(opts.updateArgs("run"), []string{"run", "--if-changed", "--qwen"}) {
		t.Fatal(opts, e)
	}
	if _, e := window.chatOptions(strings.Fields("--ram --delta")); e == nil {
		t.Fatal("SD delta")
	}
	if window.checkDevice(devInfo{}) == nil || saraBase.checkDevice(devInfo{window: window}) == nil {
		t.Fatal("wrong model")
	}
	if window.tokens() != 4096 || window.inputBytes() != 16384 || window.maxOutput() != 4066 {
		t.Fatal("window")
	}
}
func TestQwenFraming(t *testing.T) {
	f, e := qwen4096.frame("か\u3099\n:dev info\r\n!", 37)
	if e != nil || f != ":37 "+hex.EncodeToString([]byte("が\n:dev info\r\n!"))+"\n" {
		t.Fatal(f, e)
	}
	for _, v := range []string{"", strings.Repeat("x", 16385), "\xff"} {
		if _, e := qwen4096.frame(v, 2); e == nil {
			t.Fatal("bad input")
		}
	}
	if _, e := qwen4096.frame("x", 4067); e == nil {
		t.Fatal("too long")
	}
	if _, e := qwen4096.frame(strings.Repeat("!", 16384), 4066); e != nil {
		t.Fatal(e)
	}
	var p = saraPieces{window: qwen4096}
	if e := p.accept(io.Discard, strings.Fields("PIECE 1 2 23"), []int{2}); e != nil {
		t.Fatal(e)
	}
	if e := p.accept(io.Discard, strings.Fields("PIECE 2 151643 -"), []int{2, 151643}); e != nil {
		t.Fatal(e)
	}
	if e := p.verify(io.Discard, 2, "#"); e != nil {
		t.Fatal(e)
	}
	if !qwen4096.eos(151645) || !qwen4096.eos(151643) || qwen4096.eos(2) || saraBase.eos(151645) {
		t.Fatal("EOS")
	}
}
func TestQwenDevice(t *testing.T) {
	const ready = "Pi-LLM ready qwen-dev1 ready be34a60c\nDEV info ram 4ef3c76c 126b2640 be34a60c 1 idle 00000000 00000000 00000000 00000000\n"
	const caps = "DEV caps Y 1 1c000000 qw41\n"
	const input = "INPUT 151644 8948 198 2610 525 1207 16948 11 3465 553 54364 14817 13 1446 525 264 10950 17847 13 151645 198 151644 872 198 16 151645 198 151644 77091 198\n"
	const response = qwenBanner + "\n" + input + "LAYER 16 6\nLAYER 16 12\nLAYER 16 18\nLAYER 16 24\nLAYER 30 6\nLAYER 30 12\nLAYER 30 18\nLAYER 30 24\nTOKEN 1 151645 416d8d26 10 414e997a 123\nPIECE 1 151645 -\nTEXT \nSTATS tokens=1 eos=1 first_us=123 decode_us=0 total_us=123 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=0 load_us=7\n[done]\n"
	for _, cpu := range []bool{false, true} {
		var w bytes.Buffer
		d := device{&w, bufio.NewReader(strings.NewReader(ready + caps + response))}
		mode := "Y"
		if cpu {
			mode = "F"
		}
		e := d.devAskEngine(io.Discard, ":6 31\n", "", qwen4096, cpu, false)
		if e != nil || w.String() != "!:dev info\n:dev caps\n:~"+mode+"6 31\n" {
			t.Fatal(w.String(), e)
		}
	}
	for _, tc := range []struct {
		frame string
		echo  string
		ok    bool
	}{
		{"%4120", " repeat_x100=120 repeat_n=4", true},
		{"%1105", " repeat_n=1 repeat_x100=105", true},
		{"%4120", " repeat_x100=120 repeat_n=1", false},
		{"%4120", " repeat_x100=105 repeat_n=4", false},
		{"%4120", "", false},
		{"%4100", " repeat_x100=100 repeat_n=4", true},
		{"", " repeat_x100=100 repeat_n=1", true},
		{"", " repeat_x100=120 repeat_n=4", false},
	} {
		dev := device{new(bytes.Buffer), bufio.NewReader(strings.NewReader(strings.Replace(response, "load_us=7", "load_us=7"+tc.echo, 1)))}
		_, err := dev.saraGenerateWindow(":~Y"+tc.frame+"6 31\n", io.Discard, true, qwen4096)
		if (err == nil) != tc.ok || err != nil && !strings.Contains(err.Error(), "repetition penalty") {
			t.Fatal(tc, err)
		}
	}
	var check strings.Builder
	fmt.Fprintln(&check, qwenBanner)
	for i := 1; i <= 10; i++ {
		fmt.Fprintln(&check, "QCHECK 896 896 1", i)
	}
	good := check.String() + "QPASS 10 35800000\n[done]\n"
	panels := check.String() + "QCHECK 128 4864 2 11000\nQCHECK 256 896 1 12000\nQCHECK 3840 896 2 13472\nQPASS 13472 35800000\n[done]\n"
	six := strings.Replace(panels, "QPASS 13472", "QCHECK 1152 896 1 13568\nQCHECK 1152 896 2 13760\nQCHECK 1152 896 16 15296\nQPASS 15296", 1)
	for i, data := range []string{panels, six, strings.ReplaceAll(six, "15296", "15295"), strings.Replace(six, "QCHECK 1152 896 2 13760\n", "", 1), strings.ReplaceAll(panels, "13472", "13471"), strings.Replace(panels, "QCHECK 256 896 1 12000\n", "", 1)} {
		var w bytes.Buffer
		dev := device{&w, bufio.NewReader(strings.NewReader(data))}
		if err := dev.qwenDiagnostic(io.Discard); (err == nil) != (i < 2) {
			t.Fatalf("panel diagnostic %d: %v", i, err)
		}
	}
	for j, s := range []string{good, strings.Replace(good, "QPASS 10", "QPASS 9", 1), strings.Replace(good, "35800000", "7fc00000", 1), qwenBanner + "\nERROR gpu-init\n[done]\n"} {
		var w bytes.Buffer
		d := device{&w, bufio.NewReader(strings.NewReader(s))}
		if e := d.qwenDiagnostic(io.Discard); (e == nil) != (j == 0) {
			t.Fatal(j, e)
		}
	}
}

func TestQwenSampling(t *testing.T) {
	rest, s, e := qwen4096.sampling([]string{"--length", "4", "--sample=42", "--", "--sample"})
	if e != nil || s.apply(":4 31\n", io.Discard) != ":$0000002a4 31\n" || !slices.Equal(rest, []string{"--length", "4", "--", "--sample"}) {
		t.Fatal(rest, s, e)
	}
	for _, bad := range []string{"--sample=", "--sample=4294967296", "--sample=-1", "--sample --sample=3"} {
		if _, _, e := qwen4096.sampling(strings.Fields(bad)); e == nil {
			t.Fatal(bad)
		}
	}
	rest, s, e = qwen4096.sampling([]string{"--", "--sample"})
	if e != nil || s.apply(":4 31\n", io.Discard) != ":4 31\n" || len(rest) != 2 {
		t.Fatal(rest, s, e)
	}
}

func TestGreedyPenaltyOptions(t *testing.T) {
	params, window, _, err := devWindow(strings.Fields("--repeat-penalty 1.20 --qwen --repeat-ngram 4 --trace --length 8"))
	if err != nil || window != qwen4096 {
		t.Fatal(window, err)
	}
	params, _, trace, err := window.qwenFlags(params)
	if err != nil || !trace || strings.Join(params, " ") != "--repeat-penalty 1.20 --repeat-ngram 4 --length 8" {
		t.Fatal(params, err)
	}
	for _, tc := range []struct{ flags, prefix string }{
		{"--repeat-penalty=1.05", ":%1105"},
		{"--repeat-penalty 1.1", ":%1110"},
		{"--repeat-ngram 4 --repeat-penalty=1.20", ":%4120"},
		{"--repeat-ngram=1 --repeat-penalty=2", ":%1200"},
		{"--repeat-penalty=1", ":%1100"},
	} {
		args, opt, err := qwen4096.sampling(strings.Fields(tc.flags + " --length 5 -- --repeat-penalty=2"))
		if err != nil || strings.Join(args, " ") != "--length 5 -- --repeat-penalty=2" || opt.apply(":5 31\n", io.Discard) != tc.prefix+"5 31\n" {
			t.Fatal(tc, args, opt, err)
		}
	}
	for _, bad := range []string{"--repeat-penalty", "--repeat-penalty=.2", "--repeat-penalty=1.", "--repeat-penalty=1.123", "--repeat-penalty=1e0", "--repeat-penalty=nan", "--repeat-penalty=0.99", "--repeat-penalty=2.01", "--repeat-penalty=1 --repeat-penalty=1", "--repeat-penalty=1.1 --sample=1", "--sample --repeat-penalty 1.05", "--repeat-ngram=4", "--repeat-penalty=1.1 --repeat-ngram=2", "--repeat-penalty=1.1 --repeat-ngram=1 --repeat-ngram=4"} {
		if _, _, err := qwen4096.sampling(strings.Fields(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	opts := devChatOptions{window: qwen4096, penalty: true}
	if !slices.Equal(opts.updateArgs("run"), []string{"run", "--if-changed", devQwenPenaltyPath, devQwenModelPath}) {
		t.Fatal(opts)
	}
}

func TestGreedyPenaltyProtocol(t *testing.T) {
	const ready = "Pi-LLM ready qwen-dev%d ready be34a60c\nDEV info ram 4ef3c76c 126b2640 be34a60c 1 idle 00000000 00000000 00000000 00000000\nDEV caps Y 1 1c000000 qw41\n"
	for _, version := range []int{1, 2, 3} {
		var buf bytes.Buffer
		reply := fmt.Sprintf(ready, version)
		if x, e := modelFor(strings.Split(reply, "\n")[0]); x != "qwen" || e != nil {
			t.Fatal(x, e)
		}
		d := device{&buf, bufio.NewReader(strings.NewReader(reply))}
		err := d.devAskEngine(io.Discard, ":%41206 31\n", "0000000000000001", qwen4096, false, true)
		if version < 3 {
			if err == nil || !strings.Contains(err.Error(), "qwen-trio-penalty") || strings.Contains(buf.String(), ":~") {
				t.Fatal(version, err, buf.String())
			}
		} else if err == nil || !strings.HasSuffix(buf.String(), ":~@0000000000000001Y%41206 31\n") {
			t.Fatal(err, buf.String())
		}
	}
	for _, bad := range []string{"%", "%1", "%110", "%9100", "%1x00", "%1099", "%4201", "%1105$00000001", "$00000001%1105"} {
		var buf bytes.Buffer
		d := device{&buf, bufio.NewReader(strings.NewReader(""))}
		if _, err := d.saraGenerateWindow(":~Y"+bad+"6 31\n", io.Discard, false, qwen4096); err == nil || buf.Len() != 0 {
			t.Fatal(bad, err, buf.String())
		}
	}
}
