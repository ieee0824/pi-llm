package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Exercise repeated requests in one ARM process. No USB device is opened.
func TestPixelSequence(t *testing.T) {
	if os.Getenv("PIXEL_SEQUENCE") != "1" {
		t.Skip("make test-pixel-sequence")
	}
	t.Chdir("../..")
	prompts := []string{"猫", "吾輩は猫である。", "雨の降る夜", "ある日の朝、", "私はその時、",
		strings.Repeat("の", 15) + "🦊", strings.Repeat("の", 16), strings.Repeat("の", 17),
		strings.Repeat("の", 80), "……「」したしたした", "猫"}
	lengths := make([]int, len(prompts))
	switch os.Getenv("PIXEL_EXTENDED") {
	case "cache":
		// Four ordinary introductions and four ending in a repeated cue.
		prompts = []string{
			"夜が明ける前に私は家を出た。古い橋を渡る時、向こうから来た男が私の名前を呼んだ。こんな所で会うとは思わなかった。",
			"父は遠い町へ働きに出ていた。毎月の初めに父から短い手紙が来る。今月に限って十日過ぎても手紙は来なかった。",
			"その店は雨の降る日だけ戸を開ける。店の前で傘を置き中に入ると、奥から背の低い老人が出て来て、私の顔を見た。",
			"母の生まれた村には小さな川がある。子供のころは弟と二人で遊んだ。久しぶりにそこを通ると、川の上に新しい橋が出来ていた。",
			"私の飼っているのは猫だ。弟の飼っているのは犬だ。弟は朝早くから散歩に出た。私の飼っているのは",
			"兄が選んだのは赤い花だ。妹が選んだのは白い花だ。どちらも庭に咲いている。妹が選んだのは",
			"父の名前は太郎という。母の名前は春という。私はその二人の間に生まれた。父の名前は",
			"机の上にあるのは本だ。机の下にあるのは箱だ。部屋の中をもう一度見回した。机の上にあるのは",
		}
		lengths = make([]int, len(prompts))
		for i := range lengths {
			lengths[i] = 1024
		}
	case "soak":
		// Vary request sizes across replay boundaries without rebooting.
		prompts = nil
		lengths = nil
		for _, n := range []int{1024, 1, 255, 256, 257, 447, 448, 449, 639, 640, 641, 831, 832, 833, 1023, 1024} {
			prompts = append(prompts, "猫")
			lengths = append(lengths, n)
			if n == 257 || n == 641 || n == 833 {
				prompts = append(prompts, strings.Repeat("の", 76)+"🦊")
				lengths = append(lengths, 1024)
			}
		}
	case "unseen":
		prompts = []string{
			"雪の朝、庭には足跡が二つあった。", "姉が手紙を持って帰って来た。",
			"汽車が山の中で止まった。", "海の向こうに小さな灯が見える。",
			"その古い時計は祖父のものだった。", "私は弟と橋の下で待ち合わせた。",
			"先生が机の上に置いた本を開くと、", "猫は窓の外を見たまま動かない。",
		}
		lengths = make([]int, len(prompts))
		for i := range lengths {
			lengths[i] = 1024
		}
	case "quotes":
		prompts = []string{"彼は「", "私は「そうです」と答えた。", "彼は「"}
		lengths = []int{512, 512, 512}
	case "edge":
		prompts = []string{"猫", strings.Repeat("の", 80), "猫", "雨の降る夜", "吾輩は猫である。", "猫"}
		lengths = []int{0, 1024, 1, 256, 512, 0}
	case "long", "double":
		prompts = []string{"吾輩は猫である。", "雨の降る夜", "ある日の朝、", "私はその時、"}
		lengths = []int{512, 512, 512, 512}
		if os.Getenv("PIXEL_EXTENDED") == "double" {
			lengths = []int{1024, 1024, 1024, 1024}
		}
	}
	var h strings.Builder
	fmt.Fprintln(&h, "static const char *const frames[] = {")
	var counts []int
	for i, q := range prompts {
		var tx bytes.Buffer
		d := device{&tx, bufio.NewReader(strings.NewReader("Pi-LLM ready prompt-v2 pixel-a stats-v1 len1024\r\n"))}
		frame, err := d.commandLength("prompt", "", []string{q}, lengths[i])
		if err != nil {
			t.Fatal(err)
		}
		if tx.String() != "!" {
			t.Fatal("missing capability handshake")
		}
		fmt.Fprintf(&h, "%q,\n", frame)
		count := (len(frame) - 2) / 4
		if lengths[i] > 0 {
			count--
		} else {
			lengths[i] = 113 - count
		}
		counts = append(counts, count)
	}
	fmt.Fprintln(&h, "};")
	if _, err := promptFrame("pixel-a", strings.Repeat("の", 81)); err == nil {
		t.Fatal("accepted 81 tokens")
	}
	if err := os.WriteFile("build/pixel-a/sequence.h", []byte(h.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("make", "pixel-sequence-image").CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	var first string
	err := qemuTimeout("build/pixel-a/sequence.img", 12*time.Minute, func(_ io.Writer, out *bufio.Reader) error {
		for i, q := range prompts {
			data, e := readReply(out, false)
			if e != nil {
				return e
			}
			lines := strings.Split(data, "\r\n")
			if len(lines) != 5 || lines[0] != "pi-llm / pixel-a" || !strings.HasPrefix(lines[1], q) || !utf8.ValidString(data) {
				return fmt.Errorf("bad reply %d: %q", i, data)
			}
			body := strings.TrimPrefix(lines[1], q)
			if os.Getenv("PIXEL_EXTENDED") == "quotes" && countStory([]rune(lines[1])).badQuote != 0 {
				return fmt.Errorf("invalid quote transition %d", i)
			}
			r := []rune(body)
			if len(r) != lengths[i] || !stats.MatchString(lines[2]) || !strings.HasPrefix(lines[2], fmt.Sprintf("[stats tokens=%d ", len(r))) {
				return fmt.Errorf("wrong length %d: %q", i, data)
			}
			for k := 1; k <= 4; k++ {
				for j := 0; j+4*k <= len(r); j++ {
					if strings.Repeat(string(r[j:j+k]), 4) == string(r[j:j+4*k]) {
						return fmt.Errorf("loop %d at %d", i, j)
					}
				}
			}
			if i == 0 {
				first = body
			} else if os.Getenv("PIXEL_EXTENDED") == "soak" && q == prompts[0] && !strings.HasPrefix(first, body) {
				return fmt.Errorf("changed prefix at request %d, length %d", i, lengths[i])
			} else if q == prompts[0] && lengths[i] == lengths[0] && body != first {
				return fmt.Errorf("state leaked across requests")
			}
			t.Logf("%d in=%d out=%d %s", i, counts[i], len(r), lines[1])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
