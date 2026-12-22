package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ieee0824/pi-llm/internal/prepare"
	"github.com/ieee0824/pi-llm/internal/train"
)

const w2Ready = "Pi-LLM ready prompt-v2 pixel-w2 stats-v1 len1024 qpu-v1 ram1\r\n"

func TestW2Protocol(t *testing.T) {
	if id, err := modelFor(w2Ready); err != nil || id != "pixel-a" {
		t.Fatalf("W2 encoder: %q %v", id, err)
	}
	for _, args := range [][]string{
		{"--recall-weights", "weights", "雨"},
		{"--recall-weights", "", "--load-model", "model"},
		{"--load-model", "model", "--recall-weights"},
		{"--recall-weights", "x", "--recall-weights", "y", "--load-model", "m"},
	} {
		if usb(args) == nil {
			t.Fatal("accepted", args)
		}
	}
	old := strings.Replace(w2Ready, "pixel-w2", "pixel-a", 1)
	for _, tc := range []struct{ ready, file string }{{w2Ready, ""}, {old, "weights"}} {
		var tx bytes.Buffer
		d := device{&tx, bufio.NewReader(strings.NewReader(""))}
		if err := d.upload("unused", tc.file, tc.ready); err == nil || !strings.Contains(err.Error(), "pixel-w2") || tx.Len() != 0 {
			t.Fatalf("wrong RAM format should fail before reading/sending a model: %v", err)
		}
	}
}

// The test image feeds the wire parser and runs the CPU fallback in one
// boot. The Go oracle reads the original checkpoint, not the Pi export.
func TestW2Sequence(t *testing.T) {
	if os.Getenv("PIXEL_W2_TEST") != "1" {
		t.Skip("make test-pixel-w2")
	}
	t.Chdir("../..")
	model, mix := os.Getenv("PIXEL_A_MODEL"), os.Getenv("PIXEL_RECALL_WEIGHTS")
	raw, alphabet, err := prepare.PixelW2Bytes(model, mix)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 4*(999492+7) {
		t.Fatal("unexpected W2 layout", len(raw))
	}
	for name, expected := range map[string][]byte{"weights.bin": raw, "alphabet.txt": alphabet} {
		disk, err := os.ReadFile("build/prepare/pixel-a/" + name)
		if err != nil || !bytes.Equal(disk, expected) {
			t.Fatal("stale Pi export", name, err)
		}
	}
	if _, _, err := prepare.PixelABytes(model); err == nil {
		t.Fatal("W2 exported as one pass")
	}
	// Capture the entire real host frame. The ARM fixture in test_prompt.c
	// independently feeds and validates the same layout and CRCs.
	var upload bytes.Buffer
	dev := device{&upload, bufio.NewReader(strings.NewReader("pi-llm / model\r\nok ram1\r\n[done]\r\n"))}
	if err := dev.upload(model, mix, w2Ready); err != nil {
		t.Fatal(err)
	}
	prefix := fmt.Sprintf("W%08x%08x", crc32.ChecksumIEEE(alphabet), crc32.ChecksumIEEE(raw))
	frame := upload.Bytes()
	if len(frame) != len(prefix)+2*len(raw)+1 || !bytes.HasPrefix(frame, []byte(prefix)) || frame[len(frame)-1] != '\n' {
		t.Fatal("invalid model transfer frame")
	}
	decoded := make([]byte, len(raw))
	if _, err := hex.Decode(decoded, frame[len(prefix):len(frame)-1]); err != nil || !bytes.Equal(decoded, raw) {
		t.Fatal("USB transfer and SD payload differ", err)
	}
	type query struct {
		prompt string
		count  int
	}
	tests := []query{
		{"小さな駅で二人は別れた。その翌朝、", 64},
		{"猫", 12}, {"🦊", 8}, {"窓の外に🦊がいる。", 16},
		{"机の上にあるのは本だ。机の下にあるのは箱だ。部屋の中をもう一度見回した。机の上にあるのは", 32},
		{strings.Repeat("空", 80), 1},
	}
	tests = append(tests, tests[0])
	if os.Getenv("PIXEL_W2_FULL") == "1" {
		tests = append(tests, query{strings.Repeat("あの山の向こうに、雨", 8), 1024})
	}
	var header strings.Builder
	fmt.Fprintln(&header, "static const char *const frames[] = {")
	for _, tc := range tests {
		var tx bytes.Buffer
		dev := device{&tx, bufio.NewReader(strings.NewReader(w2Ready))}
		frame, err := dev.commandLength("prompt", "", []string{tc.prompt}, tc.count)
		if err != nil || tx.String() != "!" {
			t.Fatalf("frame %q: %v", tc.prompt, err)
		}
		fmt.Fprintf(&header, "%q,\n", frame)
	}
	fmt.Fprintln(&header, "};")
	if err := os.WriteFile("build/pixel-a/sequence.h", []byte(header.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("make", "pixel-sequence-image").CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	err = qemuTimeout("build/pixel-a/sequence.img", 10*time.Minute, func(_ io.Writer, out *bufio.Reader) error {
		for i, tc := range tests {
			data, e := readReply(out, false)
			if e != nil {
				return e
			}
			lines := strings.Split(data, "\r\n")
			if len(lines) != 5 || lines[0] != "pi-llm / pixel-a" || !strings.HasPrefix(lines[1], tc.prompt) || !utf8.ValidString(data) || !stats.MatchString(lines[2]) || !strings.HasPrefix(lines[2], fmt.Sprintf("[stats tokens=%d ", tc.count)) {
				return fmt.Errorf("malformed W2 reply %d: %q", i, data)
			}
			got := strings.TrimPrefix(lines[1], tc.prompt)
			want, e := train.PixelWeightedRecallText(model, mix, tc.prompt, tc.count)
			if e != nil {
				return e
			}
			if got != want {
				a, b := []rune(got), []rune(want)
				j := 0
				for j < min(len(a), len(b)) && a[j] == b[j] {
					j++
				}
				return fmt.Errorf("request %d, mismatch at character %d: ARM %q, Go %q", i, j+1, string(a[j:min(j+16, len(a))]), string(b[j:min(j+16, len(b))]))
			}
			t.Logf("request %d: %d characters match Go", i, tc.count)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
