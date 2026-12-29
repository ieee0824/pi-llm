package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestNUCFourGenerationReceipts(t *testing.T) {
	const used = "FOUR gpu serial=19 n=21 first=50 decode=78 w4=2 cpu=0 gpu=91 calls=2 checked=0 stage=4 queue=76 render=8 read=3 freq=132 samples=2 groups=640 join=1 error=none\n"
	const idle = "FOUR gpu serial=19 n=4 first=90 decode=30 w4=0 cpu=0 gpu=0 calls=0 checked=0 stage=0 queue=0 render=0 read=0 freq=0 samples=0 groups=640 join=0 error=none\n"
	var tx, status bytes.Buffer
	l := nucLink{fourSerial: 17, in: bufio.NewReader(strings.NewReader(used + idle)), out: &tx}
	for _, n := range []int{21, 4} {
		if err := l.checkFour(640, n, &status); err != nil || l.fourSerial != 19 {
			t.Fatalf("receipt %v, serial %v", err, l.fourSerial)
		}
	}
	if tx.String() != "FOUR STATS\nFOUR STATS\n" || !strings.Contains(status.String(), "GPU実行 0回") {
		t.Fatalf("%q %q", tx.String(), status.String())
	}
	for _, s := range []string{"ERROR four-mode\n", strings.Replace(used, "19", "18", 1),
		strings.Replace(used, "w4=2", "w4=1", 1), strings.Replace(used, "gpu=91", "gpu=0", 1),
		strings.Replace(used, "checked=0", "checked=4", 1), strings.Replace(used, "640", "768", 1),
		strings.Replace(used, "join=1", "join=0", 1), strings.Replace(used, "none", "four-error", 1),
		strings.Replace(used, "n=21", "n=11", 1), strings.Replace(used, "n=21", "n=21 n=21", 1),
	} {
		l = nucLink{fourSerial: 17, in: bufio.NewReader(strings.NewReader(s)), out: io.Discard}
		if l.checkFour(640, 21, io.Discard) == nil || l.fourSerial != 17 {
			t.Fatalf("bad reply %q", s)
		}
	}
}

func TestNUCFourProtectsResidentModel(t *testing.T) {
	r := nucRAM{enabled: true, fourGroups: 640}
	for _, input := range []string{"/load model.sfm", "/swap", "/kernel tile", "/port stock", "/info", "/stats injected"} {
		if err := r.command(&nucLink{}, input, io.Discard, io.Discard); !errors.Is(err, errNucRAM) {
			t.Fatalf("accepted %s", input)
		}
	}
}

func TestNUCFourOnResidentOnly(t *testing.T) {
	r := nucRAM{enabled: true, residentCRC: "1ef377ed", kernel: "pi-block-guide-avx2-pool4", port: "zswap",
		attention: "soft", swiglu: "wide", draft: "3:40:dep-80-70-70", fourGroups: 640}
	if err := r.checkPort(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []func(*nucRAM){
		func(x *nucRAM) { x.fourGroups = 128 }, func(x *nucRAM) { x.kernel = "tile" },
		func(x *nucRAM) { x.residentCRC = "00000000" }, func(x *nucRAM) { x.sim = true },
		func(x *nucRAM) { x.model = "other" }, func(x *nucRAM) { x.port = "mix" },
		func(x *nucRAM) { x.swiglu = "ref" }, func(x *nucRAM) { x.attention = "ref" },
		func(x *nucRAM) { x.draft = "1:80" },
	} {
		test := r
		bad(&test)
		if test.checkPort() == nil {
			t.Fatalf("accepted %+v", test)
		}
	}
	replies := strings.Join([]string{"RAM 1", "MODEL QW41 1929527360 1ef377ed " + r.kernel,
		"PORT zswap", "ATTENTION soft", "SWIGLU wide", "DRAFT 3 40 dep-80-70-70",
		"FOUR gpu serial=18", "FOUR gpu serial=18 n=33 groups=640 join=42 error=none",
		"MODEL QW41 1929527360 1ef377ed " + r.kernel, "DETACHED", ""}, "\n")
	var tx bytes.Buffer
	l := nucLink{in: bufio.NewReader(strings.NewReader(replies)), out: &tx}
	if err := r.start(&l, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := r.end(&l, true); err != nil {
		t.Fatal(err)
	}
	want := "CAPS\nSTATUS\nPORT zswap\nATTENTION soft\nSWIGLU wide\nDRAFT 3 40 dep-80-70-70\nFOUR GPU 640\nFOUR STATS\nSTATUS\nDETACH\n"
	if tx.String() != want {
		t.Errorf("unexpected wire %q", tx.String())
	}
}

func TestNUCFourRejectUnexpectedReceipt(t *testing.T) {
	const good = "FOUR gpu serial=25\nFOUR gpu serial=25 n=0 groups=640 join=0 error=none\n"
	for _, bad := range []string{
		"ERROR four-mode\n", "FOUR cpu serial=25\n", strings.ReplaceAll(good, "25", "01"),
		strings.ReplaceAll(good, "25", "2047"), strings.ReplaceAll(good, "25", "1"),
		strings.Replace(good, "25", "26", 1), strings.Replace(good, "640", "768", 1),
		strings.Replace(good, "640", "640 groups=512", 1), strings.Replace(good, "none", "four-mismatch", 1),
	} {
		l := nucLink{in: bufio.NewReader(strings.NewReader(bad)), out: io.Discard}
		if err := l.enableFour(640, io.Discard); err == nil {
			t.Fatalf("bad reply %q", bad)
		}
	}
}
