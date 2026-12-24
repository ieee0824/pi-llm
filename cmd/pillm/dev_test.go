package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func devTestImage(t *testing.T, model []byte) devImage {
	t.Helper()
	b := make([]byte, 128)
	binary.LittleEndian.PutUint32(b, 0xea000003)
	copy(b[4:], "PILLMDEV")
	binary.LittleEndian.PutUint32(b[12:], uint32(len(model)))
	binary.LittleEndian.PutUint32(b[16:], crc32.ChecksumIEEE(model))
	path := filepath.Join(t.TempDir(), "kernel.img")
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	k, e := openDevImage(path)
	if e != nil {
		t.Fatal(e)
	}
	return k
}
func TestDevFiles(t *testing.T) {
	model := []byte("SFM2\x64test!:\x00\n")
	k := devTestImage(t, model)
	if int(k.model.size) != len(model) || k.model.crc != crc32.ChecksumIEEE(model) || k.id.crc != crc32.ChecksumIEEE(k.data) {
		t.Fatal(k)
	}
	path := filepath.Join(t.TempDir(), "input")
	write := func(b []byte) {
		t.Helper()
		if e := os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write(model)
	f, e := openDevModel(path, k.model)
	if e != nil {
		t.Fatal(e)
	}
	f.Close()
	bad := bytes.Clone(model)
	bad[len(bad)-1] ^= 1
	for _, body := range [][]byte{model[:5], nil, bad, make([]byte, len(model))} {
		write(body)
		if f, e = openDevModel(path, k.model); e == nil {
			f.Close()
			t.Fatal("accepted invalid model")
		}
	}
	for _, pos := range []int{0, 2, 4, 11, 15} {
		bad = bytes.Clone(k.data)
		bad[pos] ^= 0xff
		write(bad)
		if _, err := openDevImage(path); err == nil {
			t.Fatal("accepted corrupt header", pos)
		}
	}
	write(k.data[:22])
	if _, err := openDevImage(path); err == nil {
		t.Fatal("short kernel")
	}
}

const devTestInfo = "DEV info sd 00000000 114ab0b2 96b9bf49 1 idle 00000000 00000000 00000000 00000000"

func TestDevReplies(t *testing.T) {
	good, e := parseDevInfo(devTestInfo)
	if e != nil || !good.valid || good.model != (devID{saraBytes, 0x96b9bf49}) {
		t.Fatal(e, good)
	}
	for _, s := range []string{"", devTestInfo + " junk", devTestInfo[:len(devTestInfo)-1], strings.Replace(devTestInfo, "114ab0b2", "ffffffff", 1), strings.Replace(devTestInfo, " idle ", " ready ", 1), strings.Replace(devTestInfo, " 1 ", " 2 ", 1), strings.Replace(devTestInfo, "96b9bf49", "96x9bf49", 1)} {
		if _, e := parseDevInfo(s); e == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	for _, s := range []string{saraReady, "Pi-LLM ready prompt-v2 pixel-a", "Pi-LLM ready sara-dev1 busy 00000000", "Pi-LLM ready sara-dev1 ready xxxx"} {
		var sent bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(s + "\r\n"))}
		if _, e := d.devWait(io.Discard); e == nil || sent.String() != "!" {
			t.Fatalf("sent %q for %q: %v", sent.Bytes(), s, e)
		}
	}
}
func TestDevFraming(t *testing.T) {
	// A non-zero offset plus bytes from the command alphabet in the payload.
	payload := []byte("xxx!\x00:\r\n\xff")
	tail := payload[3:]
	prefix := fmt.Sprintf(":dev data 00000003 %08x %08x\n", len(tail), crc32.ChecksumIEEE(tail))
	for i, s := range []string{"DEV send 00000003\nDEV ok 00000009 ready\n", "DEV send 00000002\n", "DEV send 00000003\nDEV ok 00000005 ready\n", "DEV send 00000003\nDEV error chunk-crc\n", "DEV send 00000003\nDEV ok 00000009 model\n"} {
		var sent bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(s))}
		_, err := d.wire(false).devTransfer(io.Discard, "model", bytes.NewReader(payload), 3, uint32(len(payload)))
		want := prefix + string(tail)
		if i == 1 {
			want = prefix
		}
		if (i == 0) != (err == nil) || sent.String() != want {
			t.Fatalf("case %d transmitted %q: %v", i, sent.String(), err)
		}
	}
}

func TestDevReuse(t *testing.T) {
	data := []byte("12345tableA678tableB")
	dir := t.TempDir()
	for i, name := range []string{"offsets", "rope"} {
		if err := os.WriteFile(filepath.Join(dir, name+".bin"), []byte([]string{"tableA", "tableB"}[i]), 0600); err != nil {
			t.Fatal(err)
		}
	}
	k := devImage{data: data, assets: dir}
	spans := k.spans(false)
	if len(spans) != 2 || spans[0] != (devSpan{5, 1, 6, crc32.ChecksumIEEE(data[5:11])}) || spans[1].off != 14 || spans[1].id != 4 {
		t.Fatalf("%v", spans)
	}
	for i, tc := range []struct {
		off    uint32
		in     string
		reused int
		wants  []string
		fail   bool
	}{
		{0, "DEV send 00000000\nDEV ok 00000005 kernel\nDEV ok 0000000b kernel\nDEV send 0000000b\nDEV ok 0000000e kernel\nDEV ok 00000014 ready\n", 12, []string{"12345:dev copy 00000005 00000001", "678:dev copy 0000000e 00000004"}, false},
		{5, "DEV miss 00000005\nDEV send 00000005\nDEV ok 0000000e kernel\nDEV ok 00000014 ready\n", 6, []string{"tableA678:dev copy 0000000e 00000004"}, false},
		{7, "DEV send 00000007\nDEV ok 0000000e kernel\nDEV miss 0000000e\nDEV send 0000000e\nDEV ok 00000014 ready\n", 0, []string{"bleA678:dev copy 0000000e 00000004", "tableB"}, false},
		{5, "DEV ok 0000000c kernel\n", 0, nil, true},
		{5, "DEV miss 00000006\n", 0, nil, true},
		{5, "DEV ok 0000000b ready\n", 0, nil, true},
	} {
		var sent, log bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(tc.in))}
		phase, err := d.wire(false).devTransfer(&log, "kernel", bytes.NewReader(data), tc.off, uint32(len(data)), spans...)
		if tc.fail != (err != nil) || !tc.fail && (phase != "ready" || !strings.Contains(log.String(), fmt.Sprintf("sent=%d reused=%d", len(data)-int(tc.off)-tc.reused, tc.reused))) {
			t.Fatalf("%d phase %s err %v trace %q", i, phase, err, log.String())
		}
		for _, want := range tc.wants {
			if !strings.Contains(sent.String(), want) {
				t.Fatalf("%d missing %q in %q", i, want, sent.String())
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "scores.bin"), []byte("table"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(k.spans(false)) > 0 {
		t.Fatal("overlapping local tables must disable reuse")
	}
}
func TestDevProtocol(t *testing.T) {
	for _, protocol := range []string{"sara-dev1", "sara-dev2", "sara-dev3", "sara-dev4", "sara-dev5", "sara-dev6", "sara-dev7", "sara-dev8", "sara-dev9"} {
		var w bytes.Buffer
		d := device{&w, bufio.NewReader(strings.NewReader("Pi-LLM ready " + protocol + " ready 96b9bf49\n" + devTestInfo + "\n"))}
		v, err := d.devWait(io.Discard)
		if err != nil || !v.valid || v.fast != (protocol != "sara-dev1") || v.caps != (protocol >= "sara-dev3") || v.delta != (protocol >= "sara-dev4") || v.stream != (protocol >= "sara-dev5") || v.quoted != (protocol >= "sara-dev6") || v.extra != (protocol >= "sara-dev7") || v.prefix != (protocol >= "sara-dev8") || (v.window == saraKV2048) != (protocol == "sara-dev9") || w.String() != "!:dev info\n" {
			t.Fatal(protocol, w.String(), v, err)
		}
		if err := d.saraWait("Pi-LLM ready "+protocol+" ready 96b9bf49", io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"run", "--sd-model", "kernel.img", "model.sfm"}, {"run", "--full", "--delta"}, {"run", "--sd-model", "--delta"}, {"run", "--invalid"}, {"status", "--fresh"}} {
		if err := devCommand(args, io.Discard); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Fatal(args, err)
		}
	}
}

func TestDevRetry(t *testing.T) {
	const info = "DEV info ram 00000001 114ab0b2 96b9bf49 0 model 00000040 87654321 00000040 00000003\n"
	const retry = "DEV send 00000003\nDEV error interrupted\n"
	const done = "DEV send 00000003\nDEV ok 00000009 ready\n"
	for _, tc := range []struct {
		wire     string
		attempts int
		ok       bool
	}{
		{retry + info + done, 2, true},
		{strings.Replace(retry, "interrupted", "chunk-crc", 1) + info + done, 2, true},
		{strings.Repeat(retry+info, 5), 4, false},
		{retry + strings.Replace(info, "87654321", "87654320", 1) + done, 1, false},
		{retry + strings.Replace(info, "00000003", "00000002", 1) + done, 1, false},
		{retry + strings.Replace(info, "00000003", "00000004", 1) + done, 1, false},
		{"DEV send 00000003\nDEV error model-crc\n" + info + done, 1, false},
		{"DEV send 00000003\n", 1, false},
	} {
		var sent bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(tc.wire))}
		_, err := d.wire(false).devStream(io.Discard, devID{64, 0x87654321}, "model", strings.NewReader("xxxabcdef"), 3, 9)
		if (err == nil) != tc.ok || strings.Count(sent.String(), ":dev data ") != tc.attempts {
			t.Fatalf("%v, sent %q, expected %d attempts", err, sent.String(), tc.attempts)
		}
	}
}

func TestDevStride(t *testing.T) {
	header := "pi-llm / sarashina2.2 SFM2\r\n"
	row := "STRIDE k=4096 m=1024 n=1 lo_us=1 gpu_us=2 repeat=1\r\n"
	good := header + strings.Repeat(row, 60) + "PASS cases=60 values=61440 pad=64 v3d=300000000\r\n[done]\r\n"
	for i, resp := range []string{good, strings.Replace(good, "pad=64", "pad=0", 1), strings.Replace(good, "n=1", "n=2", 1), strings.Replace(good, "lo_us=1", "lo_us=5", 1), header + "ERROR qpu-test-required\r\n[done]\r\n", header + "[done]\r\n"} {
		var sent bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(resp))}
		if e := d.devStride(io.Discard, "64"); (i == 0) != (e == nil) || sent.String() != ":stride 64\n" {
			t.Fatal(i, e, sent.String())
		}
	}
}

func TestDevRANS(t *testing.T) {
	var batch strings.Builder
	batch.WriteString("pi-llm / sarashina2.2 SFM2\r\n")
	for m := 0; m < 4; m++ {
		for i := 1; i <= 11; i++ {
			fmt.Fprintf(&batch, "RANS-AUDIT method=%d frames=%d wide=%d\r\n", m, min(i*32, 339), min(i*3, 24))
		}
	}
	batch.WriteString("PASS methods=4 frames=339 wide=24\r\nCLOCK run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 temp_mc=45000 flags=0 boost_error=0\r\n[done]\r\n")
	ok := batch.String()
	for i, in := range []string{ok, strings.Replace(ok, "frames=32 ", "frames=0 ", 1), strings.Replace(ok, "wide=24\r\nCLOCK", "wide=7\r\nCLOCK", 1), strings.Replace(ok, "boost_error=0", "boost_error=1", 1), strings.Replace(ok, "flags=0", "flags=1", 1), strings.Replace(ok, "end_arm=1000000000", "end_arm=0", 1)} {
		var w bytes.Buffer
		d := device{&w, bufio.NewReader(strings.NewReader(in))}
		err := d.devRANS(io.Discard, "audit", false)
		if (i == 0) != (err == nil) || w.String() != ":rans audit\n" {
			t.Fatal(i, err, w.String())
		}
	}
}

func TestDevOptionalTables(t *testing.T) {
	for idx, tag := range []string{"PiDevScale7\x00", "PiDevIndex7\x00"} {
		size := []int{262144, 153900}[idx]
		const at = 64
		b := make([]byte, at+16+size)
		copy(b[at:], tag)
		binary.LittleEndian.PutUint32(b[at+12:], uint32(size))
		for j := at + 16; j < len(b); j++ {
			b[j] = byte(7*j + 13)
		}
		k := devImage{data: b, assets: t.TempDir()}
		if n := len(k.spans(false)); n != 0 {
			t.Fatalf("legacy receiver offered %d tables", n)
		}
		expected := devSpan{at + 16, uint32(5 + idx), uint32(size), crc32.ChecksumIEEE(b[at+16:])}
		if p := k.spans(true); len(p) != 1 || p[0] != expected {
			t.Fatal(tag, p)
		}
		for _, body := range [][]byte{b[:at+12], b[:len(b)-1], b[at:], append(bytes.Clone(b), tag...)} {
			k.data = body
			if len(k.spans(true)) != 0 {
				t.Fatal("accepted ambiguous or truncated table", len(body))
			}
		}
		k.data = b
		for _, n := range []uint32{0, 1, ^uint32(0), uint32(size) - 1} {
			binary.LittleEndian.PutUint32(b[at+12:], n)
			if len(k.spans(true)) != 0 {
				t.Fatalf("accepted %d bytes", n)
			}
		}
		binary.LittleEndian.PutUint32(b[at+12:], uint32(size))
		b[at-1] = 0
		if err := os.WriteFile(filepath.Join(k.assets, "rope.bin"), b[at+14:at+22], 0600); err != nil {
			t.Fatal(err)
		}
		if n := len(k.spans(true)); n != 0 {
			t.Fatalf("accepted %d overlapping tables", n)
		}
	}
}
