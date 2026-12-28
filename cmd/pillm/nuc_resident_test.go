package main

import (
	"bufio"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestNucResidentKernel(t *testing.T) {
	const kernel = "pi-block-guide-avx2-pool4"
	const model = "MODEL QW41 1929527360 1ef377ed " + kernel
	r := nucRAM{enabled: true, reuse: true, residentCRC: "1ef377ed", kernel: kernel,
		port: "zswap", attention: "soft", swiglu: "wide", draft: "3:40:dep-80-70-70"}
	const init = "RAM 1\nREUSE 1\n"
	const commands = "PORT zswap\nATTENTION soft\nSWIGLU wide\nDRAFT 3 40 dep-80-70-70\n"
	var wire, status bytes.Buffer
	reply := init + model + "\n" + commands + model + "\n"
	l := nucLink{in: bufio.NewReader(strings.NewReader(reply)), out: &wire}
	if err := r.start(&l, &status); err != nil {
		t.Fatal(err)
	}
	if want := "CAPS\nREUSE\nSTATUS\n" + commands + "STATUS\n"; wire.String() != want {
		t.Fatalf("want %q got %q", want, wire.String())
	}
	for _, bad := range []string{"MODEL none " + kernel, "ERROR model",
		strings.Replace(model, "1ef377ed", "00000000", 1),
		strings.Replace(model, kernel, "tile", 1),
		strings.Replace(model, "1929527360", "965310528", 1),
		model + " more"} {
		wire.Reset()
		l = nucLink{in: bufio.NewReader(strings.NewReader(init + bad + "\n")), out: &wire}
		if err := r.start(&l, io.Discard); err == nil || wire.String() != "CAPS\nREUSE\nSTATUS\n" {
			t.Errorf("accepted %q or changed layout: %q, %v", bad, wire.String(), err)
		}
	}
}

func TestNucResidentValidation(t *testing.T) {
	const valid = "1ef377ed"
	const kernel = "pi-block-guide-avx2-pool4"
	for _, bad := range []nucRAM{
		{residentCRC: valid, kernel: kernel},
		{residentCRC: valid, port: "zswap"},
		{residentCRC: valid, kernel: kernel, port: "zswap", model: "some.sfm"},
		{residentCRC: valid, kernel: kernel, port: "zswap", sim: true},
		{residentCRC: "1Ef377ed", kernel: kernel, port: "zswap"},
		{residentCRC: "1ef377e\n", kernel: kernel, port: "zswap"},
		{residentCRC: "abcdef", kernel: kernel, port: "zswap"},
	} {
		if err := bad.checkPort(); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
