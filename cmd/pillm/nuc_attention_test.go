package main

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestNucAttentionProtocol(t *testing.T) {
	const kernel = "pi-block-guide-avx2-pool4"
	for _, mode := range strings.Split(nucAttentionModes, "|") {
		if err := (nucRAM{port: "mix", kernel: kernel, attention: mode}).checkPort(); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []nucRAM{
		{attention: "sse", kernel: kernel}, {port: "stock", attention: "check-ref", kernel: kernel},
		{port: "mix", attention: "soft\nQUIT", kernel: kernel}, {port: "bad", kernel: kernel, attention: "sse"},
	} {
		if r.checkPort() == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	for _, cmd := range []string{"/attnstats 1", "/attention check-ref", "/attention soft\nQUIT",
		"/attnmicro check-sse 128", "/attnmicro soft 0192", "/attnmicro zmm 0", "/attnmicro sse 4097",
		"/attnmicro ref 17\nQUIT", "/attnmicro soft +1", "/attnmicro sse 1 2"} {
		var tx bytes.Buffer
		l := nucLink{in: bufio.NewReader(strings.NewReader("")), out: &tx}
		if err := (nucRAM{}).command(&l, cmd, io.Discard, io.Discard); err == nil || tx.Len() != 0 {
			t.Fatalf("sent %q for %q", tx.String(), cmd)
		}
	}
	for _, tc := range []struct {
		cmd, reply string
		valid      bool
	}{
		{"/attention check-sse", "ATTENTION check-sse", true},
		{"/attention ref", "ATTENTION sse", false},
		{"/attention sse", "ERROR attention", false},
		{"/attnstats", "ATTNSTATS ref 0 0 0 0 0", true},
		{"/attnstats", "ATTNSTATS check-soft 72 72 72 73728 0", true},
		{"/attnstats", "ATTNSTATS sse 144 216 0 0 0", true},
		{"/attnstats", "ATTNSTATS zmm 72 72 71 0 0", false},
		{"/attnstats", "ATTNSTATS check-zmm 72 72 72 0 0", false},
		{"/attnstats", "ATTNSTATS sse 72 72 0 0 1", false},
		{"/attnstats", "ATTNSTATS ref 72 72 0 0 0", false},
		{"/attnstats", "ATTNSTATS soft 01 1 1 0 0", false},
		{"/attnstats", "ATTNSTATS soft 18446744073709551615 1 1 0 0", false},
		{"/attnmicro soft 192", "ATTNMICRO soft 192 43 347 5120 44", true},
		{"/attnmicro zmm 192", "ATTNMICRO soft 192 43 347 5120 44", false},
		{"/attnmicro sse 192", "ATTNMICRO sse 192 43 347 5120 0", true},
		{"/attnmicro ref 192", "ATTNMICRO ref 192 43 347 5119 0", false},
		{"/attnmicro ref 192", "ATTNMICRO ref 192 43 0 5120 0", false},
		{"/attnmicro zmm 192", "ATTNMICRO zmm 192 43 347 5120 43", false},
	} {
		l := nucLink{previous: []int{1}, in: bufio.NewReader(strings.NewReader(tc.reply + "\n")), out: io.Discard}
		err := (nucRAM{}).command(&l, tc.cmd, io.Discard, io.Discard)
		if (err == nil) != tc.valid || (l.previous == nil) != (tc.valid && strings.HasPrefix(tc.cmd, "/attention ")) {
			t.Fatalf("unexpected result for %+v: %v", tc, err)
		}
	}
}

func TestNucAttentionStart(t *testing.T) {
	const kernel = "pi-block-guide-avx2-pool4"
	const want = "KERNEL " + kernel + "\nPORT mix\nATTENTION sse\nDRAFT 1 50 prefer\n"
	var tx bytes.Buffer
	l := nucLink{in: bufio.NewReader(strings.NewReader("RAM 1\n" + want + "MODEL QW41 1929527360 1ef377ed " + kernel + "\n")), out: &tx}
	r := nucRAM{kernel: kernel, port: "mix", attention: "sse", draft: "1:50:prefer"}
	if err := r.start(&l, io.Discard); err != nil || tx.String() != "CAPS\n"+want+"STATUS\n" {
		t.Fatalf("startup: %q %v", tx.String(), err)
	}
}
