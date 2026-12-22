package main

import (
	"bufio"
	"bytes"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strings"
	"testing"
)

func checkDevQuote(t *testing.T, wire, data []byte) {
	t.Helper()
	if bytes.IndexAny(wire, "!:") >= 0 {
		t.Fatal("unquoted command starter")
	}
	var escaped bool
	pos := 0
	for _, b := range wire {
		if escaped {
			switch b {
			case 0x01, 0x1a, 0x5d:
				b ^= 0x20
			default:
				t.Fatalf("noncanonical escape %02x", b)
			}
			escaped = false
		} else if b == 0x7d {
			escaped = true
			continue
		}
		if pos >= len(data) || data[pos] != b {
			t.Fatalf("round trip mismatch at %d", pos)
		}
		pos++
	}
	if escaped || pos != len(data) {
		t.Fatal("incomplete encoding")
	}
}

func TestDevQuote(t *testing.T) {
	all := make([]byte, devChunk)
	for i := range all {
		all[i] = byte(i)
	}
	for _, b := range [][]byte{nil, all, []byte("!:dev info\n"), bytes.Repeat([]byte("!"), devChunk),
		bytes.Repeat([]byte(":"), devChunk), bytes.Repeat([]byte("}"), devChunk)} {
		encoded := devQuote(nil, b)
		checkDevQuote(t, encoded, b)
		if len(encoded) < len(b) || len(encoded) > 2*len(b) {
			t.Fatal(len(encoded))
		}
		if len(b) != 0 {
			var sent bytes.Buffer
			ack := fmt.Sprintf("DEV send 00000000\nDEV ok %08x ready\n", len(b))
			d := device{&sent, bufio.NewReader(strings.NewReader(ack))}
			phase, e := d.wire(true).devTransfer(io.Discard, "model", bytes.NewReader(b), 0, uint32(len(b)))
			header := fmt.Sprintf(":dev quoted 00000000 %08x %08x\n", len(b), crc32.ChecksumIEEE(b))
			if e != nil || phase != "ready" || !bytes.Equal(sent.Bytes(), append([]byte(header), encoded...)) {
				t.Fatal("quote wire format", e)
			}
		}
	}
	for version := 1; version <= 8; version++ {
		var sent bytes.Buffer
		hello := fmt.Sprintf("Pi-LLM ready sara-dev%d ready 96b9bf49\n%s\n", version, devTestInfo)
		d := device{&sent, bufio.NewReader(strings.NewReader(hello))}
		v, err := d.devWait(io.Discard)
		if err != nil || v.prefix != (version >= 8) || v.extra != (version >= 7) || v.quoted != (version >= 6) || v.stream != (version >= 5) || v.delta != (version >= 4) ||
			v.caps != (version >= 3) || v.fast != (version >= 2) {
			t.Fatal(version, v, err)
		}
	}
}

func TestDevQuoteModels(t *testing.T) {
	img := os.Getenv("SARA_QUOTE_IMAGE")
	if img == "" {
		t.Skip("set SARA_QUOTE_IMAGE for the full-model byte count")
	}
	root(t)
	for _, name := range []string{devModelPath, "build/sarashina/mixed/small-direct-vocab.sfm", img} {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		var payload, sent int
		raw, encoded := make([]byte, devChunk), make([]byte, 0, 2*devChunk)
		for {
			n, err := io.ReadFull(f, raw)
			if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
				f.Close()
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			encoded = devQuote(encoded[:0], raw[:n])
			checkDevQuote(t, encoded, raw[:n])
			payload += n
			sent += len(encoded)
		}
		f.Close()
		fmt.Printf("file=%s body=%d quoted=%d overhead=%.5f%%\n", name, payload, sent, 100*float64(sent-payload)/float64(payload))
		if payload == 0 || sent*100 > payload*103 {
			t.Fatal("excess overhead")
		}
	}
}
