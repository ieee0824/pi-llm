package main

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strconv"
)

// SD is opt-in. An untagged or completed file never arms a new run.
// Every unused sector must match its exact blank template.
const wm4BlankTag = "pi-llm/WM4PI.LOG/20261222/blank/"
const wm4Slots = 16

func wm4Blank() []byte {
	b := make([]byte, 1024*wm4Slots)
	for i := range 2 * wm4Slots {
		p := b[512*i:]
		copy(p, wm4BlankTag)
		p[len(wm4BlankTag)] = byte(i + 1)
	}
	return b
}

func wm4Fixture() error {
	const root = "build/hundred-compression/offline/"
	if err := os.MkdirAll(root, 0755); err != nil {
		return err
	}
	var h bytes.Buffer
	fmt.Fprintf(&h, "static const char wm4_tag[] = %q;\n", wm4BlankTag)
	h.WriteString("static const char *const wm4_frames[16] = {\n")
	for _, p := range wm4Trials {
		frame, err := promptFrame("hundred", p.prefix)
		if err != nil {
			return err
		}
		for _, id := range p.order {
			fmt.Fprintf(&h, "  %q,\n", fmt.Sprintf(":9b%02x%s", id-'0', frame[1:]))
		}
	}
	h.WriteString("};\n")
	if err := os.WriteFile(root+"frames.h", h.Bytes(), 0644); err != nil {
		return err
	}
	return os.WriteFile(root+"WM4PI.LOG", wm4Blank(), 0644)
}

func wm4Read(path string, dst io.Writer, partial bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1024*wm4Slots+1))
	if err != nil {
		return err
	}
	return wm4Records(b, dst, partial)
}

func wm4Decode(b []byte, dst io.Writer) error {
	return wm4Records(b, dst, false)
}

// Partial mode accepts an intact prefix followed only by the exact blank
// sectors. Corruption, a gap, or a mismatch within a completed pair fails.
func wm4Records(b []byte, dst io.Writer, partial bool) error {
	if len(b) != 1024*wm4Slots {
		return fmt.Errorf("WM4PI.LOG: expected 16 KiB, got %d", len(b))
	}
	count := wm4Slots
	if partial {
		template := wm4Blank()
		for count > 0 && bytes.Equal(b[(count-1)*1024:count*1024], template[(count-1)*1024:count*1024]) {
			count--
		}
		if count == 0 {
			return fmt.Errorf("WM4PI.LOG: no complete records")
		}
	}
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	if err := w.Write([]string{"round", "order", "model", "prompt", "text", "logit_fingerprint", "tokens", "generation_us", "device_request_us", "clocks"}); err != nil {
		return err
	}
	for i, p := range wm4Trials {
		var r [5]wm4Reply
		for k, digit := range p.order {
			id := int(digit - '0')
			j := 4*i + k
			if j >= count {
				break
			}
			slot := b[1024*j : 1024*(j+1)]
			le := binary.LittleEndian
			if !bytes.Equal(slot[:8], []byte("WM4DONE1")) || le.Uint32(slot[8:]) != uint32(j) {
				return fmt.Errorf("WM4PI.LOG: missing record %d", j+1)
			}
			if le.Uint32(slot[1020:]) != crc32.ChecksumIEEE(slot[:1020]) {
				return fmt.Errorf("WM4PI.LOG: checksum error in record %d", j+1)
			}
			micros, n := le.Uint32(slot[12:]), le.Uint32(slot[16:])
			if n == 0 || n > 1000 {
				return fmt.Errorf("WM4PI.LOG: invalid length %d", n)
			}
			m, err := parseWM4(string(slot[20:20+n]), p.prefix, id)
			if err != nil {
				return err
			}
			if m.Micros > int(micros) {
				return fmt.Errorf("WM4PI.LOG: impossible timing in record %d", j+1)
			}
			r[id] = m
			if err := w.Write([]string{strconv.Itoa(i + 1), strconv.Itoa(k + 1), wm4Names[id], p.prefix, m.Text, m.Fingerprint, "16", strconv.Itoa(m.Micros), strconv.Itoa(int(micros)), m.Clocks}); err != nil {
				return err
			}
		}
		for _, id := range []int{1, 3} {
			if r[id].Fingerprint != "" && r[id+1].Fingerprint != "" {
				if err := wm4Pair(r, id); err != nil {
					return fmt.Errorf("round %d: %w", i+1, err)
				}
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	_, err := out.WriteTo(dst)
	return err
}
