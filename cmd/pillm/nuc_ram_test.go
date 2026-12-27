package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNucRAMKernels(t *testing.T) {
	for _, bad := range []string{"", " pi", "pi-mp ", "Pi", "pi-trio-wide-mp\nQUIT", "pi-wide|pi-byte", "pi-trio-"} {
		if nucKernel(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
	var wire bytes.Buffer
	for _, name := range strings.Split(nucKernels, "|") {
		wire.Reset()
		in := "KERNEL " + name + "\nMODEL QW41 309012032 be34a60c " + name + "\n"
		l := nucLink{out: &wire, in: bufio.NewReader(strings.NewReader(in))}
		if err := l.setKernel(name); err != nil {
			t.Fatal(err)
		}
		if err := l.modelStatus("STATUS", io.Discard); err != nil {
			t.Fatal(err)
		}
		if wire.String() != "KERNEL "+name+"\nSTATUS\n" {
			t.Fatalf("%q", wire.String())
		}
	}
}

func TestNucVectorStats(t *testing.T) {
	for _, tc := range []struct {
		reply string
		want  string
	}{
		{"AVX2 1446 1446 1446 0 1520384", "entered=1446 changed=1446 restored=1446 skipped=0 rows=1520384"},
		{"AVX2 6 0 6 0 192", "entered=6 changed=0 restored=6 skipped=0 rows=192"},
		{"AVX2 0 0 0 964 0", "entered=0 changed=0 restored=0 skipped=964 rows=0"},
		{"AVX2 0 0 0 0 0", "entered=0 changed=0 restored=0 skipped=0 rows=0"},
	} {
		var tx, status strings.Builder
		l := nucLink{out: &tx, in: bufio.NewReader(strings.NewReader(tc.reply + "\n"))}
		if err := (nucRAM{}).command(&l, "/avx", io.Discard, &status); err != nil {
			t.Fatal(err)
		}
		if tx.String() != "VSTATS\n" || status.String() != "NUC AVX2 "+tc.want+"\n" {
			t.Errorf("wire=%q status=%q", tx.String(), status.String())
		}
	}
	for _, reply := range []string{
		"ERROR frame", "ERROR model", "AVX2 0 0 0 0", "AVX2 0 0 0 0 0 0",
		"STATS 0 0 0 0 0", "AVX2 2 2 1 0 64", "AVX2 1 2 1 0 64",
		"AVX2 0 0 0 0 8", "AVX2 0 0 0 -1 0", "AVX2 0 0 0 18446744073709551616 0",
	} {
		l := nucLink{out: io.Discard, in: bufio.NewReader(strings.NewReader(reply + "\n"))}
		if _, err := l.vectorStats(); err == nil {
			t.Errorf("accepted %q", reply)
		} else if strings.HasPrefix(reply, "ERROR") && !errors.Is(err, errNucRAM) {
			t.Errorf("unexpected legacy error %v", err)
		}
	}
}

func TestNucRAMOptions(t *testing.T) {
	for _, s := range []string{"sim --ram --info", "sim --ram --serial", "sim --ram --split bit6", "sim --ram --probe", "sim --ram --layout", "sim --ram --audit", "sim --kernel auto", "listen --ram --peer 192.168.0.1 --addr 10.0.2.100:24041", "listen --peer 10.0.2.15 --addr 10.0.2.100:24041", "pack"} {
		if err := nucCommand(strings.Fields(s), strings.NewReader(""), io.Discard, io.Discard); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	path := filepath.Join(t.TempDir(), "bad model")
	if err := os.WriteFile(path, []byte("no"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := nucOpenModel(path); err == nil {
		t.Fatal("accepted short file")
	}
	if err := os.Truncate(path, nucSmallSize); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := nucOpenModel(path); err == nil {
		t.Fatal("accepted wrong header")
	}
	if err := nucPack([]string{"--out", path, path}, io.Discard, io.Discard); err == nil {
		t.Fatal("packed invalid file")
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() != nucSmallSize {
		t.Fatal("changed input file")
	}
}

func TestNucRAMWire(t *testing.T) {
	var tx, status strings.Builder
	input := "/status\n/swap\n/kernel what\n/kernel tile\n1\n/detach\n"
	talk := (nucRAM{enabled: true}).talk(t.Context(), strings.NewReader(input), io.Discard, &status, "", 6, false, false)
	link := nucLink{out: &tx, in: bufio.NewReader(strings.NewReader("PONG\nERROR frame\n"))}
	if err := talk(&link); err == nil || tx.String() != "PING\nCAPS\n" {
		t.Fatal("missing version check")
	}
	tx.Reset()
	link.in = bufio.NewReader(strings.NewReader("PONG\nRAM 1\nMODEL none scalar\nMODEL none scalar\nERROR previous\nKERNEL tile\nERROR model\nDETACHED\n"))
	if err := talk(&link); err != nil || tx.String() != "PING\nCAPS\nSTATUS\nSTATUS\nSWAP\nKERNEL tile\n:6 31\nDETACH\n" {
		t.Fatal(tx.String(), err)
	}
	data := bytes.Repeat([]byte{0, 10, 13, 0xff, 8}, nucChunk/5+3)
	crc := crc32.ChecksumIEEE(data)
	desc := fmt.Sprintf("%d %08x", len(data), crc)
	reply := fmt.Sprintf("SEND %s\nRECEIVED %d\nRECEIVED %d\nLOADED QW41 %s\n", desc, nucChunk, len(data), desc)
	for _, test := range []struct {
		reply string
		want  int
		ok    bool
	}{
		{reply, len(data), true},
		{"ERROR memory\n", 0, false},
		{"SEND 4 00000000\n", 0, false},
		{strings.Replace(reply, "RECEIVED 4194304", "RECEIVED 8", 1), nucChunk, false},
		{strings.Replace(reply, "LOADED QW41 "+desc, "ERROR crc", 1), len(data), false},
		{strings.Replace(reply, "LOADED QW41", "LOADED QW4B", 1), len(data), false},
	} {
		tx.Reset()
		link.in = bufio.NewReaderSize(strings.NewReader(test.reply), 16)
		err := link.upload(bytes.NewReader(data), int64(len(data)), "QW41", crc, io.Discard)
		if (err == nil) != test.ok || tx.String() != "LOAD "+desc+"\n"+string(data[:test.want]) {
			t.Fatalf("sent %d, %v", tx.Len(), err)
		}
	}
}

func TestNucRounding(t *testing.T) {
	var stats nucScaleStats
	for bits, want := range map[uint32]uint16{0x3f808000: 0x3f80, 0x3f818000: 0x3f82, 0xbfff8000: 0xc000, 0x80000000: 0x8000, 0x00008000: 0} {
		if got, err := stats.round(bits); err != nil || got != want {
			t.Fatalf("%08x -> %04x: %v", bits, got, err)
		}
	}
	for _, bits := range []uint32{0x7fc00000, 0xff800000, math.Float32bits(math.MaxFloat32)} {
		if _, err := stats.round(bits); err == nil {
			t.Fatalf("accepted %08x", bits)
		}
	}
}

// Only the explicitly requested integration test transfers whole files. One
// guest boots without model.sfm. A bad replacement must leave both slots intact.
func TestNucRAMVM(t *testing.T) {
	compact := os.Getenv("NUC_RAM_TEST")
	if compact == "" {
		t.Skip("NUC_RAM_TEST must name the packed QW4B file")
	}
	t.Chdir("../..")
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Minute)
	defer cancel()
	vm := nucVM{lan: true, config: "ram " + nucGuestTCP, ram: 2048, cpus: 1, usb: true}
	const original = "MODEL QW41 309012032 be34a60c tile"
	const small = "MODEL QW4B 278139456 0d780b0f tile"
	err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		for _, p := range [][2]string{
			{"PING", "PONG"}, {"CAPS", "RAM 1"}, {"STATUS", "MODEL none scalar"}, {"SWAP", "ERROR previous"},
			{":1 31", "ERROR model"}, {"LOAD 1 12345678", "ERROR length"}, {"LOAD 309012032 bad", "ERROR checksum"},
			{"KERNEL unknown", "ERROR kernel"}, {"KERNEL fast", "KERNEL fast"}, {"KERNEL tile", "KERNEL tile"},
		} {
			if err := l.exchange(p[0], p[1]); err != nil {
				return err
			}
		}
		if err := l.loadModel(nucModel, os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("STATUS", original); err != nil {
			return err
		}
		if err := l.loadModel(compact, os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("STATUS", small); err != nil {
			return err
		}
		if err := l.exchange("SWAP", original); err != nil {
			return err
		}
		f, err := os.Open(compact)
		if err != nil {
			return err
		}
		defer f.Close()
		err = l.upload(f, nucSmallSize, "QW4B", 0, os.Stdout)
		if !errors.Is(err, errNucRAM) || !strings.Contains(err.Error(), "ERROR crc") {
			return fmt.Errorf("CRC rejection: %v", err)
		}
		if err := l.exchange("STATUS", original); err != nil {
			return err
		}
		if err := l.exchange("SWAP", small); err != nil {
			return err
		}
		if err := l.exchange("SWAP", original); err != nil {
			return err
		}
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNucRAMMultilineAndStats(t *testing.T) {
	var tx, status strings.Builder
	l := nucLink{out: &tx, in: bufio.NewReader(strings.NewReader("PONG\nRAM 1\nMODEL none scalar\nERROR model\nERROR kernel\nKERNEL pi-twin\nSTATS 7 6 0 0\nBYE\n"))}
	r := nucRAM{enabled: true}
	talk := r.talk(t.Context(), strings.NewReader("/ask null\n/ask \"a\\nb\"\n/kernel pi-mp\n/kernel pi-twin\n/stats\n/quit\n"), io.Discard, &status, "", 6, false, false)
	if err := talk(&l); err != nil {
		t.Fatal(err)
	}
	if tx.String() != "PING\nCAPS\nSTATUS\n:6 610a62\nKERNEL pi-mp\nKERNEL pi-twin\nSTATS\nQUIT\n" || !strings.Contains(status.String(), "proposed=7 accepted=6") {
		t.Fatal(tx.String(), status.String())
	}
	for _, s := range []string{"STATS -1 0 3 3", "STATS 1 2 3 0", "STATS 0 0 123 124", "STATS 3 3 0"} {
		l.in = bufio.NewReader(strings.NewReader(s + "\n"))
		if err := r.command(&l, "/stats", io.Discard, io.Discard); err == nil {
			t.Error("accepted", s)
		}
	}
}

func TestNucPrefix(t *testing.T) {
	const ids = "151644 8948 198 2610 525 1207 16948 11 3465 553 54364 14817 13 1446 525 264 10950 17847 13 151645 198 151644 872 198 16 151645 198 151644 77091 198"
	const session = "0123456789abcdef"
	reply := func(n string) string {
		msg := "INPUT " + ids + "\nPREFIX " + n + "\n"
		if n == "0" {
			msg += "PROGRESS 16 6\nPROGRESS 16 12\nPROGRESS 16 18\nPROGRESS 16 24\n"
		}
		return msg + "PROGRESS 30 6\nPROGRESS 30 12\nPROGRESS 30 18\nPROGRESS 30 24\nTOKEN 151645 10 3f800000 3e800000 -\nDONE eos\n"
	}
	var tx, timing strings.Builder
	link := nucLink{out: &tx, timing: &timing, session: session, in: bufio.NewReader(strings.NewReader(reply("0") + reply("29")))}
	for _, n := range []int{0, 29} {
		if a, err := link.ask("1", 1, io.Discard); err != nil || a.Reused != n {
			t.Fatalf("reuse=%d %v", a.Reused, err)
		}
	}
	if tx.String() != strings.Repeat(":@"+session+"1 31\n", 2) {
		t.Fatal(tx.String())
	}
	if strings.Count(timing.String(), "decode_s=0.000000 predictions_per_s=NA\n") != 2 ||
		!strings.Contains(timing.String(), "inputs=30 reused=29 predictions=1 ") {
		t.Fatal(timing.String())
	}
	old := link.previous
	for _, n := range []string{"-1", "1", "30", "31", "024", "foo", "24 5"} {
		link.previous = old
		link.in = bufio.NewReader(strings.NewReader(reply(n)))
		if _, err := link.ask("1", 1, io.Discard); err == nil {
			t.Errorf("accepted %q", n)
		}
	}
	old[24]++
	link.previous = old
	link.in = bufio.NewReader(strings.NewReader(reply("29")))
	if _, err := link.ask("1", 1, io.Discard); err == nil {
		t.Error("accepted mismatched IDs")
	}
}
