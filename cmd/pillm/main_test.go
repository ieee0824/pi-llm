package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func root(t *testing.T) { t.Helper(); t.Chdir("../..") }
func TestPixelCharacterCount(t *testing.T) {
	for _, args := range [][]string{{}, {"2"}, {"0", "missing", "猫"}, {"x", "missing", "猫"}, {"4", "missing", "猫", "extra"}, {"4", "--gate", "file"}, {"4", "--unknown", "file", "test", "猫"}, {"4", "--gate", "", "test", "猫"}} {
		err := run(append([]string{"pixel", "--chars"}, args...))
		if err == nil || !strings.Contains(err.Error(), "--chars") {
			t.Errorf("invalid count or usage %q: %v", args, err)
		}
	}
}

func TestKin(t *testing.T) {
	got, e := kinPrompt([]string{"本:持ち主:太郎", "太郎:親:結衣", "結衣:場所:玄関"}, "本:持ち主:親:場所")
	if e != nil || got != ":00a00300f00300801100800e01001501001100f00a\n" {
		t.Fatal(got, e)
	}
	for _, ask := range []string{"鍵", "未知:親", "本:未知", "鍵" + strings.Repeat(":親", 42)} {
		if _, e = kinPrompt([]string{"本:持ち主:太郎"}, ask); e == nil {
			t.Fatal(ask)
		}
	}
	if _, e = kinPrompt([]string{"太郎:親:太郎"}, "太郎:親"); e == nil {
		t.Fatal("self")
	}
}
func TestUSB(t *testing.T) {
	root(t)
	for _, tc := range []struct{ banner, model string }{{"prompt-v1 ja-1M", "ja"}, {"prompt-v1 ja-wm", "wm"}, {"prompt-v1 ja-wm10 stats-v1", "ten"}, {"prompt-v2 ja-wm45 stats-v1", "merged"}, {"prompt-v2 ja-wm100 stats-v1", "hundred"}} {
		s := "ある日、小さなロボットは"
		if tc.model == "ja" {
			s = "むかしむかし、あるところに、"
		}
		ready := "Pi-LLM ready " + tc.banner + "\r\n"
		reply := "pi-llm / test\r\n[done] in text\r\n日本語\r\n[done]\r\n"
		var tx, out bytes.Buffer
		d := device{&tx, bufio.NewReaderSize(strings.NewReader(ready+reply), 128)}
		mode, e := d.command("prompt", "", []string{s})
		if e != nil {
			t.Fatal(e)
		}
		if e = d.stream(mode, &out); e != nil {
			t.Fatal(e)
		}
		frame, e := promptFrame(tc.model, s)
		if e != nil || tx.String() != "!"+frame || out.String() != reply {
			t.Fatal(tc, tx.String(), out.String(), e)
		}
	}
	a, e := promptFrame("ten", "か\u3099")
	b, err := promptFrame("ten", "が")
	if a != b || e != nil || err != nil {
		t.Fatal(a, b, e, err)
	}
	if _, e = promptFrame("wm", strings.Repeat("あ", 81)); e == nil {
		t.Fatal("length")
	}
}
func TestPort(t *testing.T) {
	xml := `<plist><array><dict><key>idVendor</key><integer>51966</integer><key>idProduct</key><integer>16401</integer><key>USB Serial Number</key><string>PILLM1</string><key>IORegistryEntryChildren</key><array><dict><key>IOCalloutDevice</key><string>/dev/cu.usbmodem1</string></dict></array></dict></array></plist>`
	p, e := portFrom([]byte(xml))
	if e != nil || p != "/dev/cu.usbmodem1" {
		t.Fatal(p, e)
	}
	if _, e = portFrom([]byte(strings.ReplaceAll(xml, "PILLM1", "PILLM2"))); !errors.Is(e, errPiAbsent) {
		t.Fatal("wrong device")
	}
	if _, err := portFrom(nil); !errors.Is(err, errPiAbsent) {
		t.Fatal("empty USB inventory", err)
	}
	two := strings.Replace(xml, "</dict></array>", "</dict><dict><key>IOCalloutDevice</key><string>/dev/cu.usbmodem2</string></dict></array>", 1)
	if _, err := portFrom([]byte(two)); err == nil || errors.Is(err, errPiAbsent) || !strings.Contains(err.Error(), "--port") {
		t.Fatal("ambiguous ports must not be retried", err)
	}
}
func TestPhrase(t *testing.T) {
	root(t)
	if err := phrase("--check"); err != nil {
		t.Fatal(err)
	}
}
func TestKinBenchmark(t *testing.T) {
	root(t)
	rows, e := cases()
	if e != nil {
		t.Fatal(e)
	}
	var reply strings.Builder
	reply.WriteString(strings.Repeat("Pi-LLM ready kin-v1 ja-wm4k seed42\r\n", 51))
	add := func(s string) { fmt.Fprintf(&reply, "pi-llm / ja-wm4k kin-v1\r\n%s\r\n[done]\r\n", s) }
	for range 101 {
		add("台所")
	}
	for range 2 {
		for _, r := range rows {
			add(r.Answer)
		}
	}
	rw := struct {
		io.Reader
		io.Writer
	}{strings.NewReader(reply.String()), io.Discard}
	d := device{rw, bufio.NewReader(rw)}
	if e = runBench(&d, t.TempDir()); e != nil {
		t.Fatal(e)
	}
}

func TestPixelAFrame(t *testing.T) {
	model, err := modelFor("Pi-LLM ready prompt-v2 pixel-a stats-v1\r\n")
	if err != nil || model != "pixel-a" {
		t.Fatal(model, err)
	}
	v := vocab{pixel: true, ids: map[string]int{"猫": 259}, limit: 80, width: 4}
	ids, err := v.encode("猫A😀")
	if err != nil || wire(ids, v.width) != ":0103004400f300a2009b0083\n" {
		t.Fatal(ids, err)
	}
	if _, err = v.encode(strings.Repeat("😀", 21)); err == nil {
		t.Fatal("accepted more than 80 tokens")
	}
}

func TestPixelLength(t *testing.T) {
	for n, w := range map[int]string{1: ":80010103\n", 512: ":82000103\n", 1024: ":84000103\n"} {
		got, err := pixelLength(":0103\n", n)
		if err != nil || got != w {
			t.Fatalf("%d %q %v", n, got, err)
		}
	}
	for _, args := range [][]string{{"--length", "0", "猫"}, {"--length", "1025", "猫"}, {"--length", "x", "猫"}, {"--length", "42"}, {"--length", "2", "--ping"}, {"--length", "4", "--length", "2", "猫"}} {
		if usb(args) == nil {
			t.Fatal(args)
		}
	}
	var tx bytes.Buffer
	d := device{&tx, bufio.NewReader(strings.NewReader("Pi-LLM ready prompt-v2 pixel-a stats-v1\r\n"))}
	if _, err := d.commandLength("prompt", "", []string{"猫"}, 512); err == nil || tx.String() != "!" {
		t.Fatal("old firmware was sent a length request")
	}
}

func TestModelWire(t *testing.T) {
	var out bytes.Buffer
	if err := sendModel(&out, []byte("123456789"), []byte("123456789")); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "Wcbf43926cbf43926313233343536373839\n"; got != want {
		t.Fatalf("%q vs %q", got, want)
	}
	for _, args := range [][]string{{"--cpu"}, {"--load-model"}, {"--cpu", "--qpu"}, {"--cpu", "--ping"}, {"--load-model", "m", "--length", "20"}, {"--load-model", "m", "--replay"}, {"--qpu", "x"}} {
		if usb(args) == nil {
			t.Fatal(args)
		}
	}
}

func TestWeightedRecallArguments(t *testing.T) {
	for _, opts := range [][]string{
		{"--recall-weights"}, {"--recall-weights", ""},
		{"--recall-weights", "f", "--gate", "g"},
		{"--gate", "g", "--recall-weights", "f"},
		{"--recall-weights", "f", "--dampen"},
		{"--dampen", "--recall-weights", "f"},
		{"--recall", "0.06,12", "--recall-weights", "f"},
		{"--recall-weights", "f", "--recall", "0.06,12"},
		{"--recall-weights", "--dampen"},
	} {
		a := append([]string{"pixel", "--chars", "4"}, opts...)
		if err := run(append(a, "missing", "山空")); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Errorf("invalid flags %q: %v", opts, err)
		}
	}
	err := run([]string{"pixel", "--chars", "4", "--recall-weights", "missing-weights", "missing", "山空"})
	if err == nil || !strings.Contains(err.Error(), "missing-weights") {
		t.Fatalf("weights file not used: %v", err)
	}
}

func TestRecallArguments(t *testing.T) {
	for _, v := range []string{"", "0.2", "0.2,12,3", "abc,3", "0.1,x", "NaN,3", ".1,+Inf", "1.5,30"} {
		err := run([]string{"pixel", "--chars", "3", "--recall", v, "missing", "日本語"})
		if err == nil || !strings.Contains(err.Error(), "--recall") {
			t.Fatal("bad memory", v, err)
		}
	}
}

func TestDampenArguments(t *testing.T) {
	for _, a := range [][]string{
		{"--dampen"}, {"--dampen", "--dampen", "missing", "猫"},
		{"--dampen", "--gate", "file", "missing", "猫"},
		{"--gate", "file", "--dampen", "missing", "猫"},
		{"--recall", "0.06,12", "--dampen", "missing"},
	} {
		if err := run(append([]string{"pixel", "--chars", "4"}, a...)); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Fatalf("%v: %v", a, err)
		}
	}
	for _, a := range [][]string{
		{"--dampen", "missing", "猫"},
		{"--recall", "0.06,12", "--dampen", "missing", "猫"},
		{"--dampen", "--recall", "0.06,12", "missing", "猫"},
	} {
		if err := run(append([]string{"pixel", "--chars", "4"}, a...)); err == nil || !strings.Contains(err.Error(), "missing") {
			t.Fatalf("%v: %v", a, err)
		}
	}
}
