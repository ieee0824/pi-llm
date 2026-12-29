package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestNucCPUFastWire(t *testing.T) {
	const model = "MODEL QW41 1929527360 1ef377ed pi-block-guide-avx2-pool4"
	r := nucRAM{enabled: true, reuse: true, residentCRC: "1ef377ed", cpuFast: true}
	r.cpuDefaults()
	commands := "PORT znext\nATTENTION soft\nSWIGLU wide\nDRAFT " + strings.ReplaceAll(nucFastDraft, ":", " ") + "\n"
	for _, aux := range []string{"AUX " + nucFastAux, "ERROR aux", "AUX off", "AUX " + nucFastAux + " "} {
		reply := "RAM 1\nREUSE 1\n" + model + "\n" + commands + aux + "\n" + model + "\nDETACHED\n"
		var wire bytes.Buffer
		l := nucLink{in: bufio.NewReader(strings.NewReader(reply)), out: &wire}
		err := r.start(&l, io.Discard)
		want := "CAPS\nREUSE\nSTATUS\n" + commands + "AUX " + nucFastAux + "\n"
		if aux == "AUX "+nucFastAux {
			if err != nil {
				t.Fatal(err)
			}
			for _, bad := range []string{"/swap", "/load f", "/port zswap", "/kernel pi", "/swiglu ref", "/attention ref"} {
				if !errors.Is(r.command(&l, bad, io.Discard, io.Discard), errNucRAM) {
					t.Fatalf("accepted %s", bad)
				}
			}
			if err := r.end(&l, false); err != nil {
				t.Fatal(err)
			}
			want += "STATUS\nDETACH\n"
		} else if err == nil {
			t.Fatalf("accepted %q", aux)
		}
		if wire.String() != want {
			t.Fatalf("want %q got %q", want, wire.String())
		}
	}
}

func TestNucCPUFastExcludesGPUAndInvalidModel(t *testing.T) {
	for _, r := range []nucRAM{
		{sim: true}, {fourGroups: 640}, {port: "zswap"}, {draft: "1:40:prefer"},
		{kernel: "tile"}, {swiglu: "ref"}, {attention: "ref"}, {residentCRC: "decafbad"},
	} {
		r.cpuFast = true
		r.cpuDefaults()
		if r.checkPort() == nil {
			t.Fatalf("accepted %+v", r)
		}
	}
	r := nucRAM{cpuFast: true}
	r.cpuDefaults()
	if r.checkPort() != nil || r.checkInitialModel(1929527360) != nil ||
		r.checkInitialModel(10) == nil {
		t.Fatal("CPU-only model check")
	}
}
