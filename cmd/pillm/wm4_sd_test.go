package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Private sparse SD. Real device paths are never accepted. Use nonadjacent
// clusters with a sentinel file between them; compare all other bytes.
func TestWM4OfflineSD(t *testing.T) {
	if os.Getenv("WM4_OFFLINE") != "1" {
		t.Skip("make test-wm4-offline")
	}
	const root = "../../build/hundred-compression/offline/"
	image := filepath.Join(t.TempDir(), "test.img")
	f, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const base = 2048
	const total = 1 << 23 // 4 GiB ensures the SDHC (block-addressed) interface
	const fatSectors = 4096
	const fat = base + 32
	const first = fat + 2*fatSectors
	const a = first + 16
	const b = first + 48
	must(f.Truncate(total * 512))
	put := func(n int, p []byte) { t.Helper(); _, err := f.WriteAt(p, int64(n)*512); must(err) }
	get := func(n int, p []byte) { t.Helper(); _, err := f.ReadAt(p, int64(n)*512); must(err) }
	le := binary.LittleEndian
	sec := make([]byte, 512)
	sec[510], sec[511], sec[450] = 0x55, 0xaa, 12
	le.PutUint32(sec[454:], base)
	le.PutUint32(sec[458:], total-base)
	put(0, sec)
	clear(sec)
	sec[510], sec[511] = 0x55, 0xaa
	le.PutUint16(sec[11:], 512)
	sec[13], sec[14], sec[16] = 16, 32, 2
	le.PutUint32(sec[32:], total-base)
	le.PutUint32(sec[36:], fatSectors)
	le.PutUint32(sec[44:], 2)
	put(base, sec)
	clear(sec)
	for j, v := range []uint32{0xffffff8, 0xfffffff, 0xfffffff, 5, 0xfffffff, 0xfffffff} {
		le.PutUint32(sec[j*4:], v)
	}
	put(fat, sec)
	put(fat+fatSectors, sec)
	fatcopy := bytes.Clone(sec)
	clear(sec)
	copy(sec, "WM4PI   LOG")
	sec[11], sec[26] = 32, 3
	le.PutUint32(sec[28:], 16384)
	copy(sec[32:], "OTHER   BIN")
	sec[43], sec[58] = 32, 4
	le.PutUint32(sec[60:], 8192)
	put(first, sec)
	put(first+32, bytes.Repeat([]byte{0x65}, 8192))
	blank := wm4Blank()
	put(a, blank[:8192])
	put(b, blank[8192:])
	snapshot := func() []byte {
		t.Helper()
		h := sha256.New()
		for _, r := range [][2]int64{{0, a}, {a + 16, b}, {b + 16, total}} {
			_, err := io.Copy(h, io.NewSectionReader(f, r[0]*512, (r[1]-r[0])*512))
			must(err)
		}
		return h.Sum(nil)
	}
	payload := func() []byte { p := make([]byte, 16384); get(a, p[:8192]); get(b, p[8192:]); return p }
	boot := func(expected string) {
		t.Helper()
		must(f.Sync())
		before := snapshot()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		q := exec.CommandContext(ctx, "qemu-system-arm", "-M", "raspi0", "-display", "none", "-serial", "stdio", "-monitor", "none", "-nic", "none", "-bios", root+"kernel.img", "-drive", "file="+image+",if=sd,format=raw,cache=writethrough")
		out, err := q.StdoutPipe()
		must(err)
		q.Stderr = os.Stderr
		must(q.Start())
		s := bufio.NewScanner(out)
		last := ""
		for s.Scan() {
			last = s.Text()
			if strings.HasPrefix(last, "WM4 SD ") || strings.HasPrefix(last, "wm4 id=") {
				t.Log(last)
			}
			if strings.HasPrefix(last, "WM4 SD ") && last != "WM4 SD armed" {
				break
			}
		}
		_ = q.Process.Kill()
		_ = q.Wait()
		if last != expected {
			t.Fatalf("got %q, want %q: %v", last, expected, ctx.Err())
		}
		if !bytes.Equal(before, snapshot()) {
			t.Fatal("non-log sectors changed")
		}
	}
	if os.Getenv("WM4_RESUME_TEST") == "1" {
		saved, err := os.ReadFile("../../experiments/2026-12-22-hundred-pi/first-10.bin")
		must(err)
		if len(saved) != len(blank) || !bytes.Equal(saved[10*1024:], blank[10*1024:]) {
			t.Fatal("expected a 10-record prefix")
		}
		put(a, saved[:8192])
		put(b, saved[8192:])
		boot("WM4 SD verified")
		result := payload()
		if !bytes.Equal(result[:10*1024], saved[:10*1024]) {
			t.Fatal("modified existing records")
		}
		must(wm4Decode(result, io.Discard))
		boot("WM4 SD not armed")
		if !bytes.Equal(result, payload()) {
			t.Fatal("completed record changed")
		}
		saved[48] ^= 1
		put(a, saved[:8192])
		put(b, saved[8192:])
		boot("WM4 SD not armed")
		if !bytes.Equal(payload(), saved) {
			t.Fatal("resumed from a broken record")
		}
		return
	}
	boot("WM4 SD verified")
	results := payload()
	var csv bytes.Buffer
	must(wm4Decode(results, &csv))
	must(os.WriteFile(root+"qemu-results.bin", results, 0644))
	must(os.WriteFile(root+"qemu-results.csv", csv.Bytes(), 0644))
	boot("WM4 SD not armed")
	if !bytes.Equal(payload(), results) {
		t.Fatal("a second boot rewrote results")
	}
	results[1098] ^= 4
	if wm4Decode(results, io.Discard) == nil {
		t.Fatal("accepted corrupted results")
	}
	blank[len(blank)-1]++
	put(a, blank[:8192])
	put(b, blank[8192:])
	boot("WM4 SD not armed")
	if !bytes.Equal(payload(), blank) {
		t.Fatal("wrote to incompletely armed file")
	}
	blank[len(blank)-1]--
	put(b, blank[8192:])
	le.PutUint32(fatcopy[12:], 4)
	put(fat+fatSectors, fatcopy)
	boot("WM4 SD unavailable")
	if !bytes.Equal(payload(), blank) {
		t.Fatal("wrote to mismatched FAT")
	}
}
