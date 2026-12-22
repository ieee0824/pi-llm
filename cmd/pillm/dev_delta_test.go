package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func syntheticSFM(variant bool) []byte {
	var b bytes.Buffer
	b.WriteString("SFM2\x64\x01\x00\x00\x00I")
	for i := 0; i < 339; i++ {
		length := uint32(127 + i%9)
		fill := byte(i)
		if variant {
			switch i {
			case 1:
				length += 100
			case 12:
				fill++
			case 30:
				length -= 42
			}
		}
		binary.Write(&b, binary.LittleEndian, length)
		b.Write([]byte{32, 0})
		b.Write(bytes.Repeat([]byte{fill}, int(length)))
	}
	return b.Bytes()
}

func deltaCheck(t *testing.T, a, b []byte) devDeltaPlan {
	t.Helper()
	p, err := planDevDelta(bytes.NewReader(a), bytes.NewReader(b), uint32(len(a)), uint32(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	// Hash an independently reconstructed stream in destination order.
	h := sha256.New()
	var from, to, used uint32
	for _, r := range p.spans {
		if r.n < devChunk || r.id < from || r.off < to || uint64(r.id)+uint64(r.n) > uint64(len(a)) || uint64(r.off)+uint64(r.n) > uint64(len(b)) {
			t.Fatal("overlapping or out-of-bounds SD range", r)
		}
		source := a[r.id : r.id+r.n]
		if crc32.ChecksumIEEE(source) != r.crc {
			t.Fatal("wrong range checksum", r)
		}
		h.Write(b[to:r.off])
		h.Write(source)
		from, to = r.id+r.n, r.off+r.n
		used += r.n
	}
	h.Write(b[to:])
	expected := sha256.Sum256(b)
	if used != p.reused || !bytes.Equal(h.Sum(nil), expected[:]) {
		t.Fatal("wrong reconstruction")
	}
	return p
}

func TestDevDeltaPlan(t *testing.T) {
	a, b := syntheticSFM(false), syntheticSFM(true)
	p := deltaCheck(t, a, b)
	if len(p.spans) != 1 || p.frames != 336 || p.spans[0].off != p.spans[0].id+58 || p.matching <= p.reused {
		t.Fatal(p)
	}
	p = deltaCheck(t, b, a)
	if len(p.spans) != 1 || p.frames != 336 || p.spans[0].id != p.spans[0].off+58 {
		t.Fatal(p)
	}
	p = deltaCheck(t, a, a)
	if p.reused != uint32(len(a)) || p.frames != 339 || len(p.spans) != 1 {
		t.Fatal(p)
	}
	for _, bad := range [][]byte{nil, a[:8], a[:len(a)-1], append(bytes.Clone(a), 0), append([]byte("abcde"), a[5:]...)} {
		if _, err := devSFMParts(bytes.NewReader(bad), uint32(len(bad))); err == nil {
			t.Fatal("malformed SFM2 accepted")
		}
	}
	for _, at := range []int{5, 10, 10 + 6 + 127} {
		bad := bytes.Clone(a)
		binary.LittleEndian.PutUint32(bad[at:], ^uint32(0))
		if _, err := devSFMParts(bytes.NewReader(bad), uint32(len(bad))); err == nil {
			t.Fatal("oversize field accepted")
		}
	}
}

func TestDevDeltaModels(t *testing.T) {
	if os.Getenv("SARA_DELTA_TEST") != "1" {
		t.Skip("need local SFM2 models")
	}
	dir := "../../build/sarashina/mixed"
	load := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(dir, name+".sfm"))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	a := load("iso-direct-vocab")
	for _, name := range []string{"iso-direct-vocab", "small-direct-vocab", "context-direct-vocab", "block-vocab"} {
		b := load(name)
		start := time.Now()
		p := deltaCheck(t, a, b)
		fmt.Printf("RESTORED %s bytes=%d matched_frames=%d matching=%d retained=%d ranges=%d usb=%d reduction=%.3f%% check_ms=%d sha256=%x\n", name, len(b), p.frames, p.matching, p.reused, len(p.spans), len(b)-int(p.reused), 100*float64(p.reused)/float64(len(b)), time.Since(start).Milliseconds(), sha256.Sum256(b))
	}
}

func TestDevDeltaRequests(t *testing.T) {
	body := bytes.Repeat([]byte{0x39, 0x15, 0x7e, 0x92, 0xd1}, devSeedLimit/2)
	p := devDeltaPlan{spans: []devSpan{{off: 0, id: 19, n: uint32(len(body)), crc: crc32.ChecksumIEEE(body)}}}
	cuts, err := p.requests(bytes.NewReader(body))
	if err != nil || len(cuts) != 3 {
		t.Fatal(cuts, err)
	}
	var end uint32
	for _, r := range cuts {
		if r.off != end || r.id != end+19 || r.n == 0 || r.n > devSeedLimit || r.crc != crc32.ChecksumIEEE(body[end:end+r.n]) {
			t.Fatal(r)
		}
		end += r.n
	}
	if end != uint32(len(body)) {
		t.Fatal("missing end")
	}
	if _, err := p.requests(bytes.NewReader(body[:len(body)-1])); err == nil {
		t.Fatal("short target accepted")
	}
	var sent, answer, want bytes.Buffer
	const resume = 1234
	for _, r := range cuts {
		start := max(uint32(resume), r.off)
		last := r.off + r.n
		phase := "model"
		if last == end {
			phase = "ready"
		}
		fmt.Fprintf(&answer, "DEV ok %08x %s\n", last, phase)
		fmt.Fprintf(&want, ":dev seed %08x %08x %08x %08x\n", start, 19+start, last-start, crc32.ChecksumIEEE(body[start:last]))
	}
	d := device{&sent, bufio.NewReader(&answer)}
	phase, err := d.wire(false).devTransfer(io.Discard, "model", bytes.NewReader(body), resume, end, cuts...)
	if err != nil || phase != "ready" || sent.String() != want.String() || cuts[0].off != 0 {
		t.Fatal(phase, err, sent.String())
	}
	for _, p := range []devSpan{{0, 0, 0, 0}, {0, saraBytes, 1, 0}, {0, ^uint32(0), 99, 0}, {0, 0, devSeedLimit + 1, 0}} {
		sent.Reset()
		if _, e := d.wire(false).devTransfer(io.Discard, "model", bytes.NewReader(body), 0, end, p); e == nil || sent.Len() != 0 {
			t.Fatal("invalid seed emitted", p)
		}
	}
	d.reader = bufio.NewReader(strings.NewReader("DEV miss 00000000\n"))
	if _, e := d.wire(false).devTransfer(io.Discard, "model", bytes.NewReader(body), 0, end, cuts...); e == nil {
		t.Fatal("accepted SD miss")
	}
}
