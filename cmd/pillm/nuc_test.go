package main

import (
	"bufio"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestNucContinuation(t *testing.T) {
	for _, c := range []struct {
		n     int
		eos   bool
		span  float64
		count int
		rate  string
	}{
		{41, true, 1.332968, 39, "29.26"},
		{41, false, 1.332968, 40, "30.01"},
		{1, false, 0, 0, "NA"},
		{1, true, 0, 0, "NA"},
		{2, true, .01, 0, "NA"},
		{2, false, 0, 1, "NA"},
	} {
		a := nucAnswer{Tokens: make([]nucPrediction, c.n), EOS: c.eos}
		if n, rate := a.continuation(c.span); n != c.count || rate != c.rate {
			t.Errorf("n=%d eos=%t span=%v got %d %q", c.n, c.eos, c.span, n, rate)
		}
	}
}

func TestNucWire(t *testing.T) {
	const ids = "151644 8948 198 2610 525 1207 16948 11 3465 553 54364 14817 13 1446 525 264 10950 17847 13 151645 198 151644 872 198 16 151645 198 151644 77091 198"
	batch := func(n int) string {
		var b strings.Builder
		for i := 6; i <= 24; i += 6 {
			fmt.Fprintf(&b, "PROGRESS %d %d\r\n", n, i)
		}
		return b.String()
	}
	reply := "INPUT " + ids + "\r\n" + batch(16) + batch(30) + "TOKEN 10 11 3f800000 3e800000 e3\n" +
		batch(31) + "TOKEN 12 11 3f800000 3e800000 81821b\n" +
		batch(32) + "TOKEN 151645 10 3f800000 3e800000 -\nDONE eos\n"
	var tx, screen, timing strings.Builder
	l := nucLink{in: bufio.NewReaderSize(strings.NewReader(reply), 16), out: &tx, timing: &timing}
	got, err := l.ask("か\u3099\n1", 4, &screen)
	if err != nil || tx.String() != ":4 e3818c0a31\n" || screen.String() != `あ\x1b` || got.Text != "あ\x1b" || !got.EOS || len(got.Tokens) != 3 || got.Tokens[0].Logit != 1 || got.Tokens[0].Second != 0.25 {
		t.Fatalf("%+v %v output=%q sent=%q", got, err, screen.String(), tx.String())
	}
	if !strings.HasPrefix(timing.String(), "NUC timing inputs=30 reused=0 predictions=3 first_s=") ||
		!strings.Contains(timing.String(), " predictions_per_s=") ||
		!strings.Contains(timing.String(), "\nNUC request first_s=") || !strings.Contains(timing.String(), " total_s=") {
		t.Fatal(timing.String())
	}
	if strings.Contains(timing.String(), "継続出力") {
		t.Fatal("human-readable timing on wire log")
	}
	var progress strings.Builder
	l.in = bufio.NewReader(strings.NewReader(reply))
	l.progress = &progress
	if _, err := l.ask("1", 4, io.Discard); err != nil || !strings.Contains(progress.String(), "継続出力 1トークン、") {
		t.Fatalf("progress %q: %v", progress.String(), err)
	}
	l.progress = nil
	timing.Reset()
	for _, bad := range [][2]string{
		{"INPUT", "ERROR"}, {"151644", "151643"}, {" 872 ", " 999999 "}, {"16 6", "16 12"},
		{"TOKEN 10", "TOKEN 11"}, {"3f800000", "7f800000"}, {"3e800000", "7fc00000"},
		{"3e800000", "40000000"}, {"e3\n", "0x\n"}, {"-\n", "61\n"},
		{"DONE eos", "DONE limit"}, {"DONE eos\n", ""},
	} {
		b := strings.Replace(reply, bad[0], bad[1], 1)
		l.in = bufio.NewReader(strings.NewReader(b))
		if _, err := l.ask("1", 4, io.Discard); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if timing.Len() != 0 {
		t.Fatalf("reported timing for incomplete replies: %q", timing.String())
	}
}

func TestNucInteractive(t *testing.T) {
	var tx, status strings.Builder
	l := &nucLink{in: bufio.NewReader(strings.NewReader("PONG\nERROR context\nERROR input\nBYE\n")), out: &tx}
	talk := nucTalk(t.Context(), strings.NewReader("a\nb\n/quit\n"), io.Discard, &status, "", 4, false, false)
	if err := talk(l); err != nil {
		t.Fatal(err)
	}
	if tx.String() != "PING\n:4 61\n:4 62\nQUIT\n" || strings.Count(status.String(), errNucQuestion.Error()) != 2 {
		t.Fatalf("tx=%q status=%q", tx.String(), status.String())
	}
}

func TestNucOptions(t *testing.T) {
	for _, v := range []string{"0.0.0.0:1", ":1", "localhost:80", "10.0.0.1:0", "192.168.5.255:80", "198.51.100.1:45", "[::1]:80"} {
		if _, e := nucAddress(v); e == nil {
			t.Errorf("accepted %q", v)
		}
	}
	if _, e := nucAddress("192.168.50.1:24041"); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"sim --split invalid", "sim --split xor8 --ping", "sim --layout --probe", "sim --ping foo", "sim --memory 128", "sim --memory 65537", "sim --length 4097", "listen", "sim --timeout 0s", "sim --addr 127.0.0.1:80", "sim --probe --audit"} {
		if e := nucCommand(strings.Fields(s), strings.NewReader(""), io.Discard, io.Discard); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	vm := nucVM{lan: true, ram: 5120, cpus: 4}
	a := vm.args("build/nuc/vm-1", "/test/code.fd", 12345)
	if !slices.Contains(a, "user,id=lan,restrict=on,guestfwd=tcp:10.0.2.100:24041-tcp:127.0.0.1:12345") || !slices.Contains(a, "if=none,id=esp,file=fat:build/nuc/vm-1/fat,format=raw,readonly=on") {
		t.Fatal(a)
	}
}
