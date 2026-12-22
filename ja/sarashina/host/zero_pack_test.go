//go:build sarafm

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDevManifest(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"assets", "boot"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0700); err != nil {
			t.Fatal(err)
		}
	}
	staging := filepath.Join(dir, "boot", "model.sfm")
	write := func(f, s string) {
		t.Helper()
		if err := os.WriteFile(f, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(staging, "model")
	model, err := zeroDigest(staging)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devManifest(dir, "mix", model); err == nil {
		t.Fatal("missing index accepted")
	}
	assets := []string{"model.addr", "names.bin", "offsets.bin", "scores.bin", "hashes.bin", "rope.bin", "index.rs"}
	for _, f := range assets {
		write(filepath.Join(dir, "assets", f), f)
	}
	manifest, err := devManifest(dir, "mix", model)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := devManifest(dir, "mix2", model)
	if err != nil || bytes.Equal(manifest, changed) {
		t.Fatal("stale packer", err)
	}
	for _, f := range assets {
		path := filepath.Join(dir, "assets", f)
		write(path, f+"!")
		changed, err = devManifest(dir, "mix", model)
		if err != nil || bytes.Equal(manifest, changed) {
			t.Fatal("stale table", f, err)
		}
		write(path, f)
	}
	check, err := devManifest(dir, "mix", model)
	if err != nil || !bytes.Equal(check, manifest) {
		t.Fatal("cache mismatch", err)
	}
	write(staging, "wrong")
	if _, err := devManifest(dir, "mix", model); err == nil {
		t.Fatal("damaged boot model accepted")
	}
}

// Independently start the reference decoder at the generated midpoint.
func TestDevMidpoint(t *testing.T) {
	for _, size := range []int{2, 4096, 8192, 65536, 196608} {
		for _, symbols := range []int{1, 2, 15, 256} {
			raw := make([]byte, size)
			for i := range raw {
				raw[i] = byte((i*i + i/79 + i/17) % symbols)
			}
			data := compressBytes(nil, raw)
			pos, state := devMidpoint(data, len(raw))
			count := int(le.Uint16(data))
			if count == 0 {
				if pos != 0 || state != 0 {
					t.Fatal("raw stream with state")
				}
				continue
			}
			n := 2 + count*3
			second := le.AppendUint32(append([]byte(nil), data[:n]...), state)
			second = append(second, data[n+4+int(pos):]...)
			second = append(second, 47)
			out := make([]byte, size/2)
			rest := expandBytes(second, out)
			if !bytes.Equal(rest, []byte{47}) || !bytes.Equal(out, raw[size/2:]) {
				t.Fatal(size, symbols, pos, state)
			}
		}
	}
}

func TestDevANSSeek(t *testing.T) {
	for _, symbols := range []int{1, 2, 15, 256} {
		const rows, width = 128, 64
		raw := make([]byte, rows*width)
		var seed uint32 = 317
		for i := range raw {
			seed = seed*1664525 + 1013904223
			raw[i] = byte(int(seed>>24) % symbols)
		}
		body := compressBytes(nil, raw)
		var dec devANS
		dec.start(body)
		if symbols == 256 && !dec.raw {
			t.Fatal("expected raw case")
		}
		for y := 0; y < rows; y += devEmbedStep {
			rest := raw[y*width:]
			if dec.raw {
				if !bytes.Equal(rest, body[dec.pos:]) || dec.state != 0 {
					t.Fatal("raw mismatch", y)
				}
			} else {
				n := 2 + 3*int(le.Uint16(body))
				again := le.AppendUint32(bytes.Clone(body[:n]), dec.state)
				again = append(again, body[dec.pos:]...)
				got := make([]byte, len(rest))
				if len(expandBytes(again, got)) != 0 || !bytes.Equal(got, rest) {
					t.Fatal("restart mismatch", symbols, y)
				}
			}
			dec.skip(body, devEmbedStep*width)
		}
		if int(dec.pos) != len(body) || (!dec.raw && dec.state != lower) {
			t.Fatal("bad end", dec.pos, len(body))
		}
	}
}
