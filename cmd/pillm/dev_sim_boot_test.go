package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDevSimFlags(t *testing.T) {
	for _, v := range []struct {
		line, pass string
		packed, ok bool
	}{
		{"--prepack --reuse --length 6", "--reuse --length 6", true, true},
		{"--length 2 --prepack 猫", "--length 2 猫", true, true},
		{"-- --prepack", "-- --prepack", false, true},
		{"--prepack -- --prepack", "-- --prepack", true, true},
		{"--length --prepack 3", "--length --prepack 3", false, false},
		{"--prepack --prepack", "", false, false},
		{"--reuse --prepack --keep-open", "--reuse --keep-open", true, false},
	} {
		pass, packed, err := devSimFlags(strings.Fields(v.line))
		if err == nil {
			if strings.Join(pass, " ") != v.pass || packed != v.packed {
				t.Fatal(v, pass, packed)
			}
			_, _, _, err = devSimOptions(pass)
		}
		if (err == nil) != v.ok {
			t.Fatal(v, err)
		}
	}
	for _, prepack := range []bool{false, true} {
		b := devSimEntry(0x12345678, prepack)
		want := uint32(0x504c4431)
		if prepack {
			want++
		}
		if binary.LittleEndian.Uint32(b[20:24]) != want || binary.LittleEndian.Uint32(b[24:]) != 0x12345678 {
			t.Fatal(b)
		}
	}
}

func TestDevSimSnapshotChanged(t *testing.T) {
	model := []byte("SFM2\x64original")
	k := devTestImage(t, model)
	f, e := os.CreateTemp(t.TempDir(), "model")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	model[7] ^= 1
	if _, e = f.Write(model); e != nil {
		t.Fatal(e)
	}
	if _, e = devSimBootFiles(context.Background(), t.TempDir(), k, f, false); e == nil || !strings.Contains(e.Error(), "changed") {
		t.Fatal(e)
	}
	if _, e = devSimBootFiles(context.Background(), t.TempDir(), k, f, true); e == nil || !strings.Contains(e.Error(), "packed RAM") {
		t.Fatal(e)
	}
}

func bootTestBin(t *testing.T) string {
	t.Helper()
	if os.Getenv("SARA_SIM_BOOT_TEST") != "1" {
		t.Skip("requires QEMU and a local P4 dev build")
	}
	root(t)
	bin, err := exec.LookPath("qemu-system-arm")
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

func bootAnswer(t *testing.T, g *devSimGuest) []string {
	t.Helper()
	var wire bytes.Buffer
	answer, err := g.saraGenerate(":F6 日本の首都はどこですか。\n", &wire, true)
	if err != nil || answer.text != "日本の首都は東京です。" || len(answer.ids) != 6 {
		t.Fatalf("answer: %v %s", err, wire.String())
	}
	var scores []string
	for _, line := range strings.Split(wire.String(), "\n") {
		if strings.HasPrefix(line, "INPUT ") {
			scores = append(scores, line)
		}
		if strings.HasPrefix(line, "TOKEN ") {
			fields := strings.Fields(line)
			if len(fields) < 7 {
				t.Fatal(line)
			}
			scores = append(scores, strings.Join(fields[:6], " "))
		}
	}
	if len(scores) != 7 {
		t.Fatal("missing comparison positions", scores)
	}
	return scores
}

func TestDevSimBootTimes(t *testing.T) {
	compareSimBoot(t, "ABBAAB")
}

func TestDevSimParallelBootTimes(t *testing.T) {
	compareSimBoot(t, "BCCBBC")
}

func TestDevSimTotalBootTimes(t *testing.T) {
	compareSimBoot(t, "ACCAAC")
}

func compareSimBoot(t *testing.T, order string) {
	t.Helper()
	bin := bootTestBin(t)
	var expected []string
	var measured [2][]int64
	var image devID
	for i, variant := range order {
		slot := 0
		if byte(variant) == order[1] {
			slot = 1
		}
		switch variant {
		case 'B':
			t.Setenv("SARA_SIM_WORKERS", "1")
		case 'C':
			t.Setenv("SARA_SIM_WORKERS", "4")
		}
		started := time.Now()
		k, model, err := devSimPair()
		if err != nil {
			t.Fatal(err)
		}
		packed := variant != 'A'
		g, err := startDevSim(t.Context(), bin, k, model, false, packed, io.Discard)
		elapsed := time.Since(started).Microseconds()
		model.Close()
		if err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
		func() {
			defer g.close()
			if i == 0 {
				image = k.id
			}
			if k.id != image || k.model != (devID{saraBytes, 0x96b9bf49}) || g.caps.digest != 0xe6d9b407 ||
				(g.caps.packUS == 0) != packed || g.caps.verifyUS == 0 {
				t.Fatalf("wrong boot: %+v", g.caps)
			}
			scores := bootAnswer(t, g)
			if i == 0 {
				expected = scores
				for _, line := range scores {
					fmt.Println(line)
				}
			}
			if !slices.Equal(expected, scores) {
				t.Fatal("different scores", scores)
			}
			measured[slot] = append(measured[slot], elapsed)
			fmt.Printf("RUN %d %c host_us=%d image=%08x model=%08x layout=%s packed_crc=%08x arm_pack_us=%d arm_verify_us=%d matched_top2=12\n", i+1, variant, elapsed, k.id.crc, k.model.crc, g.caps.layout, g.caps.digest, g.caps.packUS, g.caps.verifyUS)
		}()
	}
	for _, v := range measured {
		slices.Sort(v)
	}
	a, b := measured[0][1], measured[1][1]
	fmt.Printf("MEDIAN %c=%d %c=%d reduction=%.2f%% speedup=%.3f\n", order[0], a, order[1], b, 100*(1-float64(b)/float64(a)), float64(a)/float64(b))
}

func TestDevSimCorruptPackedBank(t *testing.T) {
	bin := bootTestBin(t)
	k, model, err := devSimPair()
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	banks, err := devSimBootFiles(ctx, dir, k, model, true)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "bank-high.bin"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	at := int64(banks.high) - 1
	b := make([]byte, 1)
	if _, err = f.ReadAt(b, at); err != nil {
		f.Close()
		t.Fatal(err)
	}
	b[0] ^= 1
	_, err = f.WriteAt(b, at)
	if closeErr := f.Close(); closeErr != nil || err != nil {
		t.Fatal(err, closeErr)
	}
	cmd := devSimCommand(ctx, bin, dir, true)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := saraReadLine(bufio.NewReader(out))
	cancel()
	_ = cmd.Wait()
	if err != nil || line != "SARA ERROR pack-crc" {
		t.Fatalf("corrupt high bank %q: %v", line, err)
	}
	fmt.Printf("PASS bit flip at high[%d] rejected before ready: %s\n", at, line)
}

func TestDevSimPackedAlternate(t *testing.T) {
	bin := bootTestBin(t)
	alt := os.Getenv("SARA_DEV_SIM_ALTERNATE")
	if alt == "" {
		t.Skip("also set SARA_DEV_SIM_ALTERNATE and SARA_DEV_SIM_MODEL")
	}
	k, err := openDevImage(alt)
	if err != nil {
		t.Fatal(err)
	}
	m, err := openDevModel(os.Getenv("SARA_DEV_SIM_MODEL"), k.model)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	g, err := startDevSim(t.Context(), bin, k, m, false, true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	want := devCompactDigest[k.model]
	if k.layout == "q4" && k.model == (devID{saraBytes, 0x96b9bf49}) {
		want = 0xf68d9245
	} else if k.layout != "q4bits" {
		t.Fatal("need a q4 or q4bits fixture")
	}
	if want == 0 || g.caps.layout != k.layout || g.caps.digest != want {
		t.Fatal(g.caps)
	}
	fmt.Printf("PASS alternate image=%08x model=%08x layout=%s packed_crc=%08x 日本の首都は東京です。 %v\n", k.id.crc, k.model.crc, g.caps.layout, g.caps.digest, bootAnswer(t, g))
}

// Separate from the boot timer. Include edits, an exact repeat, shortening,
// unrelated input and byte fallback, not just the fixed boot prompt.
func TestDevSimPromptParity(t *testing.T) {
	if os.Getenv("SARA_SIM_PROMPT_TEST") != "1" {
		t.Skip("make test-sarashina-sim-prompts")
	}
	root(t)
	bin, err := exec.LookPath("qemu-system-arm")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SARA_SIM_WORKERS", "4")
	const blue = "日本語の「青」を英語で一語だけ書いてください。"
	questions := []struct {
		prompt string
		limit  int
	}{
		{"日本語の「赤」を英語で一語だけ書いてください。", 12},
		{blue, 12},
		{blue, 8},
		{"日本語の「青」", 8},
		{"朝の駅で手紙を拾った。続きを一文で。", 12},
		{"小さな🍎が2個。さらに1個。合計は？", 10},
	}
	var reference []prefixTrial
	var image devID
	run := func(prepack bool) {
		t.Helper()
		k, f, err := devSimPair()
		if err != nil {
			t.Fatal(err)
		}
		g, err := startDevSim(t.Context(), bin, k, f, prepack, prepack, io.Discard)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		defer g.close()
		if !prepack {
			image = k.id
		}
		if k.id != image || k.model != (devID{saraBytes, 0x96b9bf49}) || g.caps.digest != 0xe6d9b407 {
			t.Fatal("unexpected kernel, model or digest")
		}
		tag := ""
		if prepack {
			tag = "@9891aabb1234cdef"
		}
		fmt.Printf("guest prepack=%t reuse=%t image=%08x model=%08x packed_crc=%08x\n", prepack, tag != "", k.id.crc, k.model.crc, g.caps.digest)
		var last []int
		for i, q := range questions {
			p := prefixRequest(t, g.device, "F", q.limit, tag, q.prompt)
			fmt.Printf("prompt=%d limit=%d reused=%d inputs=%v ids=%v question=%q answer=%q\n", i+1, q.limit, p.reused, p.inputs, p.ids, q.prompt, p.text)
			want := 0
			if prepack {
				want = commonInput(last, p.inputs)
				ref := reference[i]
				p.same(t, ref)
				if !slices.Equal(p.ids, ref.ids) {
					t.Fatalf("changed generated IDs: %v vs %v", p.ids, ref.ids)
				}
			} else {
				reference = append(reference, p)
				fmt.Printf("top2 %d %q\n", i+1, p.scores)
			}
			if p.reused != want || len(p.ids) == 0 || len(p.ids) > q.limit {
				t.Fatalf("incorrect reuse or token count at %d: got %d want %d tokens=%d", i+1, p.reused, want, len(p.ids))
			}
			last = p.inputs
		}
	}
	run(false)
	run(true)
	total := 0
	for _, p := range reference {
		total += len(p.ids)
	}
	fmt.Printf("PASS prompts=%d positions=%d top2=%d input and output IDs, scores, text and reuse counts matched\n", len(reference), total, total*2)
}
