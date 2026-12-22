package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// Flip one non-escaped byte in the first quoted block on QEMU only.
// No serial device is acquired or probed by this test.
type devFlipOnce struct {
	io.ReadWriter
	armed, flipped bool
}

func (f *devFlipOnce) Write(p []byte) (int, error) {
	if f.armed {
		f.armed = false
		p = bytes.Clone(p)
		for i, b := range p {
			if b < 0x10 && (i == 0 || p[i-1] != 0x7d) {
				p[i] ^= 1
				f.flipped = true
				break
			}
		}
	} else if !f.flipped && bytes.HasPrefix(p, []byte(":dev quoted ")) {
		f.armed = true
	}
	return f.ReadWriter.Write(p)
}

// The actual boot archive and its independent Go packing digest must
// both match a measured fixture before we rely on the fixed answer.
var devCompactDigest = map[devID]uint32{
	{saraBytes, 0x96b9bf49}: 0x4f0df4be,
	{298149068, 0xc1e2d768}: 0x7072c0e8,
	{299979436, 0x55bbd86f}: 0x33ca7c83,
	{299978718, 0x98652e5a}: 0xc994b10a,
}

// Only the virtual UART is used. The model at cold boot must come from
// the virtual FAT32 card, not a -device loader shortcut. The host helper
// below never opens a serial device on the Mac.
func TestDevQEMU(t *testing.T) {
	if os.Getenv("SARA_DEV_TEST") != "1" {
		t.Skip("make test-sarashina-dev")
	}
	root(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	img := os.Getenv("SARA_DEV_TEST_IMAGE")
	if img == "" {
		img = devKernelPath
	}
	k, err := openDevImage(img)
	must(err)
	original := k.model == (devID{saraBytes, 0x96b9bf49})
	coldName := devModelPath
	if !original {
		coldName = os.Getenv("SARA_DEV_TEST_COLD_MODEL")
		if coldName == "" || devCompactDigest[k.model] == 0 {
			t.Fatal("cold boot test needs an independently verified SFM2 test fixture")
		}
		src, err := openDevModel(coldName, k.model)
		must(err)
		must(src.Close())
	}
	sd := newSaraSizedTestDisk(t, coldName, int64(k.model.size), false, false, false)
	must(sd.disk.Sync())
	hash := sd.beforeLog()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()
	args := []string{"-M", "raspi0", "-display", "none", "-monitor", "none", "-serial", "stdio", "-nic", "none",
		"-bios", img, "-drive", "file=" + sd.disk.Name() + ",format=raw,if=sd,snapshot=on"}
	if os.Getenv("SARA_DEV_TEST_ICOUNT") == "1" {
		// For a full-model transfer, decouple guest inactivity timeouts
		// from pauses in host scheduling. Never use virtual time to infer
		// the speed of a physical Pi.
		args = append(args, "-icount", "shift=1,sleep=off")
		fmt.Println("QEMU icount shift=1,sleep=off")
	}
	guest := exec.CommandContext(ctx, "qemu-system-arm", args...)
	guest.Stderr = os.Stderr
	in, err := guest.StdinPipe()
	must(err)
	out, err := guest.StdoutPipe()
	must(err)
	must(guest.Start())
	defer func() { cancel(); guest.Wait() }()
	d := device{struct {
		io.Reader
		io.Writer
	}{out, in}, bufio.NewReaderSize(out, 16384)}
	line := func(prefix string) {
		t.Helper()
		s, err := d.reader.ReadString('\n')
		must(err)
		fmt.Print(s)
		if !strings.HasPrefix(s, prefix) {
			t.Fatalf("want %q got %q", prefix, s)
		}
	}
	line("SARA SD 1")
	line(fmt.Sprintf("SARA MODEL ready crc=%08x", k.model.crc))
	v, err := d.devWait(os.Stdout)
	must(err)
	if v.source != "sd" || !v.valid || v.phase != "idle" || v.model != k.model {
		t.Fatal(v)
	}
	if os.Getenv("SARA_DEV_TEST_COLD_CHAT") == "1" {
		if !original || v.fast {
			t.Fatal("cold chat needs the original SD receiver")
		}
		testDevColdChat(t, &d, k.model)
		if sd.beforeLog() != hash {
			t.Fatal("changed test disk")
		}
		fmt.Println("PASS original virtual disk unchanged")
		return
	}
	packed := os.Getenv("SARA_DEV_TEST_PACKED") == "1"
	wantMode, wantCRC := "I", uint32(0xf68d9245)
	if os.Getenv("SARA_DEV_TEST_DIRECT") == "1" {
		wantMode, wantCRC = "J", 0xe6d9b407
		if os.Getenv("SARA_DEV_TEST_DUAL") == "1" {
			wantMode = "K"
		}
		if os.Getenv("SARA_DEV_TEST_ROWS") == "1" {
			wantMode = "L"
		}
		if os.Getenv("SARA_DEV_TEST_SCALE_AHEAD") == "1" {
			wantMode = "M"
		}
		if os.Getenv("SARA_DEV_TEST_SCALE_LUT") == "1" {
			wantMode = "N"
		}
		if os.Getenv("SARA_DEV_TEST_DUAL_LUT") == "1" {
			wantMode = "O"
		}
		if os.Getenv("SARA_DEV_TEST_PAIR_Q4") == "1" {
			wantMode = "P"
		}
		if os.Getenv("SARA_DEV_TEST_WORKERS_10") == "1" {
			wantMode = "Q"
		}
		if os.Getenv("SARA_DEV_TEST_WORKERS_12") == "1" {
			wantMode = "S"
		}
		if os.Getenv("SARA_DEV_TEST_GQA") == "1" {
			wantMode = "U"
		}
		if os.Getenv("SARA_DEV_TEST_KV_HEADS") == "1" {
			wantMode = "V"
		}
		if os.Getenv("SARA_DEV_TEST_TMU_AHEAD") == "1" {
			wantMode = "W"
		}
		if os.Getenv("SARA_DEV_TEST_QUAD_Q4") == "1" {
			wantMode = "X"
		}
		if os.Getenv("SARA_DEV_TEST_SCALE_WORDS") == "1" {
			wantMode = "Y"
		}
		if os.Getenv("SARA_DEV_TEST_SCALE_PLD") == "1" {
			wantMode = "Z"
		}
	}
	if k.layout == "q4bits" {
		wantCRC = devCompactDigest[k.model]
	}
	if packed != k.packed {
		t.Fatalf("layout mismatch: packed=%v header=%v", packed, k.packed)
	}
	v.print(os.Stdout)
	if v.caps {
		caps, e := d.devCapabilities(v)
		must(e)
		caps.print(os.Stdout)
		if caps.checked || (os.Getenv("SARA_DEV_TEST_EAGER") == "1" && !packed && caps.mode != "H") || (packed && (caps.mode != wantMode || caps.packUS == 0 || caps.digest != wantCRC)) {
			t.Fatal(caps)
		}
	}
	if os.Getenv("SARA_DEV_TEST_RANS") == "1" {
		must(d.devRANS(os.Stdout, "audit", true))
		must(d.devRANS(os.Stdout, "0", true))
		must(d.devRANS(os.Stdout, "3", true))
		fmt.Println("PASS rANS all four decoders including paired states")
	}
	if os.Getenv("SARA_DEV_TEST_PITCH") == "1" || os.Getenv("SARA_DEV_TEST_EAGER") == "1" {
		modes := "G"
		if os.Getenv("SARA_DEV_TEST_EAGER") == "1" {
			modes += "H"
		}
		if packed {
			modes = wantMode
			_, e := io.WriteString(in, ":H1 猫\n")
			must(e)
			line("pi-llm / sarashina2.2 SFM2")
			line("ERROR wrong-layout")
			line("[done]")
		}
		for _, mode := range modes {
			_, err := fmt.Fprintf(in, ":%c1 猫\n", mode)
			must(err)
			line("pi-llm / sarashina2.2 SFM2")
			line("ERROR qpu-test-required")
			line("[done]")
		}
		must(d.saraDiagnostic(true, os.Stdout))
		fmt.Println("PASS accelerated and row-padded CRC audit, no unverified GPU execution")
	}
	if os.Getenv("SARA_DEV_TEST_STRIDE") == "1" {
		for _, q := range []struct{ cmd, reason string }{{":stride 5\n", "stride-plan"}, {":stride 0\n", "qpu-test-required"}} {
			_, err := io.WriteString(in, q.cmd)
			must(err)
			line("pi-llm / sarashina2.2 SFM2")
			line("ERROR " + q.reason)
			line("[done]")
		}
		fmt.Println("PASS stride rejects invalid padding and unverified QPU")
	}
	reject := func(cmd, why string) {
		t.Helper()
		_, e := d.devSend(cmd)
		if e == nil || !strings.Contains(e.Error(), "DEV error "+why) {
			t.Fatalf("%s: %v", cmd, e)
		}
		fmt.Printf("REJECT %s\n", why)
	}
	reject("run 00000000", "not-ready")
	reject("begin 00800001 00000000", "length")
	reject("begin 00000001 00000000", "length")
	begin := func(x devImage) {
		t.Helper()
		u, e := d.devQuery(fmt.Sprintf("begin %08x %08x", x.id.size, x.id.crc))
		must(e)
		if u.phase != "kernel" || u.k != 0 || u.pending != x.id {
			t.Fatal(u)
		}
	}
	sendPart := func(s string, b []byte) {
		t.Helper()
		h, e := d.devSend(s)
		must(e)
		if h != "DEV send 00000000" {
			t.Fatalf("bad ack %q", h)
		}
		_, e = in.Write(b)
		must(e)
	}
	tableCount := func(v devInfo) int {
		if v.extra {
			return 7
		}
		return 5
	}
	begin(k)
	if v.fast {
		if len(k.spans(v.extra)) != tableCount(v) {
			t.Fatalf("expected %d reusable tables for the test kernel, got %v", tableCount(v), k.spans(v.extra))
		}
		reject(fmt.Sprintf("copy 00000000 %08x 00000004 00000000", tableCount(v)), "table")
		reject("copy 00000001 00000000 00000004 00000000", "range")
		reject("copy 00000000 00000000 ffffffff 00000000", "range")
		reject("sd", "sd-model")
		for _, p := range k.spans(v.extra) {
			msg, e := d.devSend(fmt.Sprintf("copy 00000000 %08x %08x %08x", p.id, p.n, p.crc^1))
			if e != nil || msg != "DEV miss 00000000" {
				t.Fatal(p, e, msg)
			}
		}
		fmt.Println("PASS each wrong table CRC leaves the offset unchanged")
	}
	reject("data 00000001 00000001 00000000", "range")
	reject("data 00000000 00008001 00000000", "range")
	sendPart("data 00000000 00000002 00000000", []byte("ab"))
	line("DEV error chunk-crc")
	sendPart("data 00000000 00000020 00000000", []byte("!\r:\n"))
	line("DEV error interrupted")
	ready, err := d.devWait(os.Stdout)
	must(err)
	if ready.k != 0 || !ready.valid {
		t.Fatal(ready)
	}
	if v.quoted {
		// Finish a late frame only after seeing the guest's timeout.
		// The raw control shows that the old format can cause extra
		// replies. It is a status query on the virtual UART only.
		late := []byte("a!:dev info\n")
		sendPart(fmt.Sprintf("data 00000000 %08x 00000000", len(late)), late[:1])
		line("DEV error interrupted")
		_, e := in.Write(late[1:])
		must(e)
		if v.prefix {
			line("Pi-LLM ready sara-dev8 ready ")
		} else if v.extra {
			line("Pi-LLM ready sara-dev7 ready ")
		} else {
			line("Pi-LLM ready sara-dev6 ready ")
		}
		line("DEV info ")
		fmt.Println("CONTROL delayed raw bytes produced two unsolicited replies")
		encoded := devQuote(nil, late)
		sendPart(fmt.Sprintf("quoted 00000000 %08x 00000000", len(late)), encoded[:2])
		line("DEV error interrupted")
		_, e = in.Write(encoded[2:])
		must(e)
		// A different response from either unsolicited message will
		// fail each comparison below, even if those messages are delayed.
		reject("run 00000000", "not-ready")
		for _, bad := range [][]byte{{0x7d, 'x'}, {'!'}, {':'}} {
			sendPart("quoted 00000000 00000001 00000000", bad)
			line("DEV error encoding")
		}
		state, e := d.devWait(os.Stdout)
		must(e)
		if !state.valid || state.k != 0 || state.pending != k.id || state.phase != "kernel" {
			t.Fatal(state)
		}
		fmt.Println("PASS delayed quoted suffix ignored, invalid encodings refused, offset=0")
	}
	wrong := k
	wrong.id.size = 64
	wrong.id.crc = 0
	begin(wrong)
	if _, err = d.wire(false).devTransfer(os.Stdout, "kernel", bytes.NewReader(k.data), 0, 64); err == nil || !strings.Contains(err.Error(), "image-crc") {
		t.Fatal("missed bad kernel CRC", err)
	}
	reject("run 00000000", "not-ready")
	wrong.data = make([]byte, 64)
	wrong.id.crc = crc32.ChecksumIEEE(wrong.data)
	begin(wrong)
	if _, err = d.wire(false).devTransfer(os.Stdout, "kernel", bytes.NewReader(wrong.data), 0, 64); err == nil || !strings.Contains(err.Error(), "DEV error image") {
		t.Fatal("accepted wrong image header", err)
	}
	fmt.Println("PASS corruption and timeout rejected")
	startPart := func(b []byte, next string) {
		t.Helper()
		sendPart(fmt.Sprintf("data 00000000 %08x %08x", len(b), crc32.ChecksumIEEE(b)), b)
		line(fmt.Sprintf("DEV ok %08x %s", len(b), next))
	}
	begin(k)
	startPart(k.data[:devChunk], "kernel")
	before, e := d.devWait(os.Stdout)
	must(e)
	preview := k
	preview.planOnly = true
	var plan bytes.Buffer
	must(d.devRun(io.MultiWriter(os.Stdout, &plan), preview, "", false))
	afterPlan, e := d.devWait(os.Stdout)
	must(e)
	if before != afterPlan || before.k != devChunk || !strings.Contains(plan.String(), "resume=32768 ") || !strings.Contains(plan.String(), "source=ram resume=0 sd=0 usb=0") {
		t.Fatal("preview altered the pending transfer or failed to show its offset")
	}
	fmt.Println("PASS preview preserves pending kernel offset and active model")
	if v.quoted {
		fault := &devFlipOnce{ReadWriter: d.ReadWriter}
		withFault := device{fault, d.reader}
		var trace bytes.Buffer
		must(withFault.devRun(io.MultiWriter(os.Stdout, &trace), k, "", false))
		if !fault.flipped || strings.Count(trace.String(), " retry=") != 1 || !strings.Contains(trace.String(), "reason=\"DEV error chunk-crc\"") {
			t.Fatal("lost or repeated chunk retry")
		}
		fmt.Println("PASS one quoted-block CRC error retried at the guest-confirmed offset")
	} else {
		must(d.devRun(os.Stdout, k, "", false))
	}
	kept := k
	kept.ifChanged = true
	var keptOutput bytes.Buffer
	must(d.devRun(io.MultiWriter(os.Stdout, &keptOutput), kept, "", false))
	if !strings.Contains(keptOutput.String(), "RAM unchanged, 0 bytes sent") {
		t.Fatalf("unneeded activation: %s", keptOutput.String())
	}
	fmt.Println("PASS identical active RAM firmware needs no update")
	if packed {
		current, e := d.devWait(os.Stdout)
		must(e)
		c, e := d.devCapabilities(current)
		must(e)
		if c.mode != wantMode || c.packUS != 0 || c.digest != wantCRC {
			t.Fatal("warm pack was not reused", c)
		}
		fmt.Println("PASS verifier checked original packed weights without converting again")
		if os.Getenv("SARA_DEV_TEST_READY") == "1" {
			if !devWarmPacked(current, c, k) {
				t.Fatal("expected verified RAM receiver")
			}
			must(d.devRunInterval(os.Stdout, k, "", false, 50*time.Millisecond))
			reloaded, e := d.devWait(os.Stdout)
			must(e)
			next, e := d.devCapabilities(reloaded)
			must(e)
			if reloaded != current || next.mode != c.mode || next.layout != c.layout || next.packUS != 0 ||
				next.digest != wantCRC || next.checked {
				t.Fatal("unexpected state after fast polling", reloaded, next)
			}
			fmt.Println("PASS 50ms polling after a second RAM activation, packed weights preserved")
		}
	}
	if v.fast && original {
		// Manufacture an incompatible, deliberately incomplete pair. The
		// original weights can be reloaded from SD without a power cycle.
		bad := k
		bad.data = bytes.Clone(k.data[:64])
		binary.LittleEndian.PutUint32(bad.data[16:], k.model.crc^1)
		bad.id = devID{64, crc32.ChecksumIEEE(bad.data)}
		begin(bad)
		startPart(bad.data, "model")
		reject("sd", "sd-model")
		if v.delta {
			for _, r := range []string{
				"00000001 00000000 00000001", "00000000 ffffffff 00000001",
				"00000000 00000000 00200001", "00000000 00000000 00000000",
				fmt.Sprintf("00000000 %08x 00000002", saraBytes-1),
			} {
				reject("seed "+r+" 00000000", "seed-range")
			}
			reject("seed 00000000 00000001 00002119 00000000", "seed-crc")
			missing, err := d.devWait(os.Stdout)
			must(err)
			if missing.m != 0 || missing.valid || missing.phase != "model" {
				t.Fatal(missing)
			}
			fmt.Println("PASS out-of-range SD reads rejected, bad CRC cannot advance or infer")
		}
		startPart([]byte("corrupt"), "model")
		blocked, err := d.devWait(os.Stdout)
		must(err)
		if blocked.valid || blocked.m != 7 || blocked.phase != "model" {
			t.Fatal(blocked)
		}
		if v.delta {
			// Source and destination have different alignments. Cross the
			// 3 -> 5 FAT gap, resume in a partial cluster, then skip many
			// clusters. Any read of the foreign cluster fails the span CRC.
			src, e := os.Open(coldName)
			must(e)
			defer src.Close()
			pos := 7
			for _, r := range [][2]int{
				{0, 10*8192 + 17},
				{10*8192 + 17, 10*8192 - 16},
				{128 * 8192, 9 * 8192},
				{saraBytes - 8333, 8333},
			} {
				off, n := r[0], r[1]
				data := make([]byte, n)
				_, e = src.ReadAt(data, int64(off))
				must(e)
				s, e := d.devSend(fmt.Sprintf("seed %08x %08x %08x %08x", pos, off, n, crc32.ChecksumIEEE(data)))
				must(e)
				pos += n
				if s != fmt.Sprintf("DEV ok %08x model", pos) {
					t.Fatal("SD extent", s)
				}
			}
			partial, e := d.devWait(os.Stdout)
			must(e)
			if partial.m != uint32(pos) || partial.valid || partial.phase != "model" {
				t.Fatal(partial)
			}
			fmt.Println("PASS fragmented, unaligned, partial, aligned, skipped and last SD ranges")
		}
		reject(fmt.Sprintf("run %08x", bad.id.crc), "not-ready")
		restore := k
		restore.sdModel = true
		var status bytes.Buffer
		must(d.devRun(io.MultiWriter(&status, os.Stdout), restore, "", false))
		var reused uint32
		for _, p := range k.spans(v.extra) {
			reused += p.n
		}
		if !strings.Contains(status.String(), fmt.Sprintf("reused=%d\n", reused)) || !strings.Contains(status.String(), "SD model verified") {
			t.Fatal(status.String())
		}
		fmt.Printf("PASS %d tables reused and damaged model restored from virtual SD\n", tableCount(v))
	}
	// A second image may use a different index. Deliberately stop after
	// one model chunk and try to infer. Recovery mode must reject this.
	if alt := os.Getenv("SARA_DEV_TEST_ALTERNATE"); alt != "" {
		other, e := openDevImage(alt)
		must(e)
		if other.model == k.model {
			t.Fatal("alternate must use different weights")
		}
		name := os.Getenv("SARA_DEV_TEST_MODEL")
		model, e := openDevModel(name, other.model)
		must(e)
		defer model.Close()
		begin(other)
		p, e := d.wire(false).devTransfer(os.Stdout, "kernel", bytes.NewReader(other.data), 0, other.id.size)
		must(e)
		if p != "model" {
			t.Fatal("expected model request", p)
		}
		buf := make([]byte, devChunk)
		_, e = model.ReadAt(buf, 0)
		must(e)
		if os.Getenv("SARA_DEV_TEST_DELTA") == "1" {
			if !v.delta {
				t.Fatal("need SD range support")
			}
			other.delta = true
			crc := crc32.ChecksumIEEE(buf)
			s, e := d.devSend(fmt.Sprintf("seed 00000000 00000000 %08x %08x", len(buf), crc))
			must(e)
			if s != fmt.Sprintf("DEV ok %08x model", len(buf)) {
				t.Fatal(s)
			}
			reject(fmt.Sprintf("seed %08x 00000000 00000001 00000000", len(buf)), "seed-range")
			fmt.Println("PASS first 32 KiB reused from SD, rewind refused")
		} else {
			startPart(buf, "model")
		}
		blocked, e := d.devWait(os.Stdout)
		must(e)
		if blocked.valid || blocked.m != devChunk || blocked.phase != "model" {
			t.Fatal(blocked)
		}
		blocked.print(os.Stdout)
		reject(fmt.Sprintf("run %08x", other.id.crc), "not-ready")
		_, e = io.WriteString(in, ":1 猫\n")
		must(e)
		line("ERROR recovery")
		line("[done]")
		var trace bytes.Buffer
		must(d.devRun(io.MultiWriter(os.Stdout, &trace), other, name, false))
		if other.delta {
			if !strings.Contains(trace.String(), "delta frames=") || !strings.Contains(trace.String(), "model bytes=298149068 resume=32768") || !strings.Contains(trace.String(), "sent=121296109 reused=176820191") {
				t.Fatal("incomplete delta accounting")
			}
			fmt.Println("PASS resumed SD/USB delta, 121296109 literal bytes, no second raw model in RAM")
		}
		must(d.saraDiagnostic(true, os.Stdout))
		if other.layout == "q4bits" {
			cold, e := d.devWait(os.Stdout)
			must(e)
			c, e := d.devCapabilities(cold)
			must(e)
			if !cold.valid || cold.model != (devID{298149068, 0xc1e2d768}) || c.checked ||
				c.layout != "q4bits" || c.digest != 0x7072c0e8 || c.packUS == 0 {
				t.Fatal("wrong compact scale activation", cold, c)
			}
			other.delta = false
			must(d.devRun(os.Stdout, other, "", false))
			hot, e := d.devWait(os.Stdout)
			must(e)
			h, e := d.devCapabilities(hot)
			must(e)
			if !hot.valid || hot.model != cold.model || h.checked || h.mode != c.mode ||
				h.layout != c.layout || h.digest != c.digest || h.packUS != 0 {
				t.Fatal("compact scale reuse failed", hot, h)
			}
			fmt.Println("PASS P4V3 model=298149068 CRC=7072c0e8, warm weights reused")
		}
	}
	r, err := d.saraGenerate(":F6 日本の首都はどこですか。\n", os.Stdout, true)
	must(err)
	if !slices.Equal(r.ids, []int{1791, 31072, 302, 1077, 355, 278}) || r.text != "日本の首都は東京です。" {
		t.Fatalf("unexpected answer %v %q", r.ids, r.text)
	}
	after, e := d.devWait(os.Stdout)
	must(e)
	if after.source != "ram" || !after.valid || after.phase != "idle" {
		t.Fatal(after)
	}
	if after.stream {
		var rendered bytes.Buffer
		next, e := d.saraGenerate(":~F6 日本の首都はどこですか。\n", &rendered, false)
		must(e)
		if !slices.Equal(next.ids, r.ids) || next.text != r.text || strings.Count(rendered.String(), r.text) != 1 {
			t.Fatal("streaming changed output", rendered.String())
		}
		fmt.Println("PASS streamed CPU output matched all six IDs and the final text exactly once")
	}
	if os.Getenv("SARA_DEV_TEST_PREFIX") == "1" && !after.prefix {
		t.Fatal("missing prefix cache")
	}
	if after.prefix {
		testDevPrefixQEMU(t, &d)
	}
	if original && after.model != k.model && after.fast && k.layout == "q4x16" {
		// After exercising a different model, take the --if-changed
		// path used by ask --ram and chat --ram. Check the estimate
		// and the actual read, then ask again under the original model.
		var trace bytes.Buffer
		w := io.MultiWriter(os.Stdout, &trace)
		opts := devChatOptions{ram: true, limit: 2}
		update := func(action string) error {
			args := opts.updateArgs(action)
			if action != "status" {
				// Use the test's pinned image and model, even if a build
				// finishes in the default directory during this test.
				args = append(args, img, coldName)
			}
			return devUpdateCommand(devConnected(&d), args, w)
		}
		ask := func(q string) error {
			// In the virtual guest only CPU inference is available.
			must(d.saraDiagnostic(true, os.Stdout))
			next, err := d.saraGenerate(":F"+q[1:], os.Stdout, true)
			must(err)
			if !slices.Equal(r.ids, next.ids) || r.text != next.text {
				t.Fatal("unexpected answer after SD restore", next)
			}
			return nil
		}
		const script = "/status\n/plan\n/reload\n/plan\n/reload\n/length 6\n日本の首都はどこですか。\n/quit\n"
		must(devChatLoop(strings.NewReader(script), w, opts.limit, ask, update))
		for _, want := range []string{"source=sd resume=0 sd=290107570 usb=0", "SD model verified, 0 bytes sent",
			"plan only action=keep", "RAM unchanged, 0 bytes sent"} {
			if strings.Count(trace.String(), want) != 1 {
				t.Fatalf("missing or duplicate %q in chat: %s", want, trace.String())
			}
		}
		active, e := d.devWait(os.Stdout)
		must(e)
		c, e := d.devCapabilities(active)
		must(e)
		if !active.valid || active.source != "ram" || active.phase != "idle" || active.image != k.id.crc ||
			active.model != k.model || c.layout != k.layout || c.digest != 0xe6d9b407 || c.packUS == 0 || c.checked {
			t.Fatal("wrong restored state", active, c)
		}
		fmt.Println("PASS chat /status /plan /reload restored model, then kept RAM on the second reload")
		fmt.Println("PASS alternate to original via --if-changed, no USB weights, q4x16 audit and CPU answer")
	}
	if path := os.Getenv("SARA_DEV_TEST_CROSS"); path != "" {
		dst, e := openDevImage(path)
		must(e)
		if !packed || !dst.packed || dst.layout == k.layout || dst.model != k.model {
			t.Fatal("need different packed layouts with the same SD model")
		}
		must(d.devRun(os.Stdout, dst, "", false))
		u, e := d.devWait(os.Stdout)
		must(e)
		c, e := d.devCapabilities(u)
		must(e)
		digest := map[string]uint32{"q4": 0xf68d9245, "q4x16": 0xe6d9b407, "q4bits": devCompactDigest[k.model]}[dst.layout]
		if u.phase != "idle" || !u.valid || u.model != dst.model || c.layout != dst.layout || c.checked || c.packUS == 0 || c.digest != digest {
			t.Fatalf("wrong packed layout or missing conversion: %+v %+v", u, c)
		}
		must(d.saraDiagnostic(true, os.Stdout))
		next, e := d.saraGenerate(":F6 日本の首都はどこですか。\n", os.Stdout, true)
		must(e)
		if !slices.Equal(r.ids, next.ids) || r.text != next.text {
			t.Fatal("packed layout conversion changed the output")
		}
		fmt.Printf("PASS %s -> %s rebuilt using SD without USB model upload, same output\n", k.layout, dst.layout)
	}
	if path := os.Getenv("SARA_DEV_TEST_UNPACK"); packed && path != "" {
		orig, e := openDevImage(path)
		must(e)
		if orig.packed || orig.model != k.model {
			t.Fatal("need a compatible raw SFM2 kernel")
		}
		must(d.devRun(os.Stdout, orig, "", false))
		u, e := d.devWait(os.Stdout)
		must(e)
		c, e := d.devCapabilities(u)
		must(e)
		if c.layout != "sfm2" || c.mode != "H" {
			t.Fatal(c)
		}
		must(d.saraDiagnostic(true, os.Stdout))
		fmt.Println("PASS packed to compressed kernel restored original SFM2 without sending weights")
	}
	if path := os.Getenv("SARA_DEV_TEST_UPGRADE"); path != "" {
		dst, e := openDevImage(path)
		must(e)
		if v.fast || packed || !dst.packed || dst.layout != "q4x16" || dst.model != k.model {
			t.Fatal("upgrade needs the original SD receiver and a q4x16 image for the same model")
		}
		for step := 0; step < 2; step++ {
			var trace bytes.Buffer
			must(d.devRun(io.MultiWriter(&trace, os.Stdout), dst, "", false))
			u, e := d.devWait(os.Stdout)
			must(e)
			c, e := d.devCapabilities(u)
			must(e)
			if !u.stream || !u.delta || !u.fast || !u.valid || u.phase != "idle" || u.model != dst.model || u.image != dst.id.crc ||
				c.layout != dst.layout || c.digest != 0xe6d9b407 || c.checked || (c.packUS > 0) != (step == 0) {
				t.Fatalf("wrong upgrade state, step %d: %+v %+v", step, u, c)
			}
			var reused uint32
			if step > 0 {
				if len(dst.spans(u.extra)) != tableCount(u) {
					t.Fatal("missing tables for warm update")
				}
				for _, s := range dst.spans(u.extra) {
					reused += s.n
				}
			}
			expected := fmt.Sprintf("sent=%d reused=%d\n", dst.id.size-reused, reused)
			if !strings.Contains(trace.String(), expected) || !strings.Contains(trace.String(), "model reused, 0 bytes sent") {
				t.Fatalf("unexpected upgrade accounting, want %q", expected)
			}
			must(d.saraDiagnostic(true, os.Stdout))
			var rendered bytes.Buffer
			next, e := d.saraGenerate(":~F6 日本の首都はどこですか。\n", &rendered, false)
			must(e)
			if !slices.Equal(next.ids, r.ids) || next.text != r.text || strings.Count(rendered.String(), r.text) != 1 {
				t.Fatal("upgrade changed reply", rendered.String())
			}
			fmt.Printf("PASS upgrade step=%d mode=%s same six IDs, single streamed output, no weights sent\n", step, c.mode)
		}
	}
	if sd.beforeLog() != hash {
		t.Fatal("changed test disk")
	}
	fmt.Println("PASS RAM handoff, resume, inference and post-inference status")
}

// Exercise the command recommended after a power cycle, starting from the
// original SD receiver and a single emulated UART. No GPU is emulated,
// so run the subsequent prompt explicitly in CPU mode on that same link.
func testDevColdChat(t *testing.T, d *device, model devID) {
	t.Helper()
	dst, err := openDevImage(devKernelPath)
	if err != nil || dst.layout != "q4x16" || dst.model != model {
		t.Fatal("need current 290 MB Y kernel", err)
	}
	var trace bytes.Buffer
	w := io.MultiWriter(&trace, os.Stdout)
	args := strings.Fields("chat --keep-open --ram --reuse --length 24")
	steps := strings.NewReader("/status\n/plan\n/reload\n/quit\n")
	opened := 0
	err = devTalk(args, steps, w, func(fn func(*device) error) error {
		opened++
		return fn(d)
	})
	if err != nil || opened != 1 || steps.Len() != 0 {
		t.Fatalf("chat: opens=%d remaining=%d err=%v", opened, steps.Len(), err)
	}
	for _, want := range []string{"source=sd", "model reused, 0 bytes sent", "plan only action=keep",
		"RAM unchanged, 0 bytes sent", fmt.Sprintf("sent=%d reused=0", dst.id.size)} {
		if !strings.Contains(trace.String(), want) {
			t.Fatal("missing", want)
		}
	}
	v, err := d.devWait(w)
	if err != nil || !v.valid || v.source != "ram" || v.phase != "idle" || !v.prefix || v.image != dst.id.crc || v.model != model {
		t.Fatal("post-update", err, v)
	}
	c, err := d.devCapabilities(v)
	if err != nil || c.layout != dst.layout || c.digest != 0xe6d9b407 || c.packUS == 0 || c.verifyUS == 0 || c.checked {
		t.Fatal("post-update capabilities", err, c)
	}
	p := prefixRequest(t, d, "F", 6, "@0123456789abcdef", "日本の首都はどこですか。")
	if p.text != "日本の首都は東京です。" || p.reused != 0 || len(p.ids) != 6 {
		t.Fatal(p.raw)
	}
	fmt.Printf("PASS cold chat opens=1 target=%08x kernel=%d model_bytes_sent=0 packed=%08x plan=keep reload=keep CPU=%s ids=%v\n",
		v.image, dst.id.size, c.digest, p.text, p.ids)
}
