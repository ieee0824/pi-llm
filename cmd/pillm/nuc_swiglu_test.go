package main

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestNucGateProtocol(t *testing.T) {
	const kernel = "pi-block-guide-avx2-pool4"
	const start = "KERNEL " + kernel + "\nPORT zswap\nATTENTION soft\nSWIGLU wide\nDRAFT 1 50 prefer\n"
	r := nucRAM{kernel: kernel, port: "zswap", attention: "soft", swiglu: "wide", draft: "1:50:prefer"}
	var out bytes.Buffer
	l := nucLink{in: bufio.NewReader(strings.NewReader("RAM 1\n" + start + "MODEL QW41 1929527360 1ef377ed " + kernel + "\n")), out: &out}
	if err := r.start(&l, io.Discard); err != nil || out.String() != "CAPS\n"+start+"STATUS\n" {
		t.Fatalf("setup %q %v", out.String(), err)
	}
	r.attention = ""
	r.port = ""
	if err := r.checkPort(); err == nil {
		t.Fatal("accepted without --port")
	}
	r.port = "stock"
	r.swiglu = "check-ref"
	if err := r.checkPort(); err == nil {
		t.Fatal("accepted invalid name")
	}
	for _, cmd := range []string{"/swiglu check-ref", "/swiglu wide\nQUIT", "/swiglu", "/glustats 1",
		"/glumicro", "/glumicro ref 0", "/glumicro check-wide", "/glumicro sse\nPING"} {
		var tx bytes.Buffer
		link := nucLink{in: bufio.NewReader(strings.NewReader("")), out: &tx}
		if err := (nucRAM{}).command(&link, cmd, io.Discard, io.Discard); err == nil || tx.Len() != 0 {
			t.Fatalf("sent %q for %q", tx.String(), cmd)
		}
	}
	for _, tc := range []struct {
		cmd, reply string
		valid      bool
	}{
		{"/swiglu check-sse", "SWIGLU check-sse", true}, {"/swiglu wide", "ERROR swiglu", false},
		{"/glustats", "GLUSTATS ref 0 0 0 0", true}, {"/glustats", "GLUSTATS sse 36 0 0 0", true},
		{"/glustats", "GLUSTATS ref 36 0 0 0", false}, {"/glustats", "GLUSTATS check-wide 36 36 396288 0", true},
		{"/glustats", "GLUSTATS check-wide 36 36 396287 0", false}, {"/glustats", "GLUSTATS check-sse 36 0 396288 1", false},
		{"/glustats", "GLUSTATS wide 36 35 0 0", false}, {"/glustats", "GLUSTATS wide 0 0 00 0", false},
		{"/glustats", "GLUSTATS check-sse 18446744073709551615 0 0 0", false},
		{"/glumicro wide", "GLUMICRO wide 36 1 407296 37", true}, {"/glumicro wide", "GLUMICRO wide 36 1 407296 36", false},
		{"/glumicro sse", "GLUMICRO sse 36 7 407296 0", true}, {"/glumicro ref", "GLUMICRO ref 36 0 407296 0", false},
		{"/glumicro ref", "GLUMICRO sse 36 7 407296 0", false},
	} {
		link := nucLink{previous: []int{3}, in: bufio.NewReader(strings.NewReader(tc.reply + "\n")), out: io.Discard}
		err := (nucRAM{}).command(&link, tc.cmd, io.Discard, io.Discard)
		if (err == nil) != tc.valid || (link.previous == nil) != (tc.valid && strings.HasPrefix(tc.cmd, "/swiglu ")) {
			t.Fatalf("case %+v: %v", tc, err)
		}
	}
}
