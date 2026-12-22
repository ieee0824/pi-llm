package main

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func TestSaraCommand(t *testing.T) {
	var sent bytes.Buffer
	d := device{&sent, bufio.NewReader(strings.NewReader(saraReady + "\r\n"))}
	f, err := d.commandLength("prompt", "", []string{"日本語 ! : 🍣"}, 0)
	if err != nil || f != ":6 日本語 ! : 🍣\n" || sent.String() != "!" {
		t.Fatal(f, err, sent.String())
	}
	for _, s := range []string{"", "a\rb", "a\nb", "a▁", strings.Repeat("a", 4097), "\xff"} {
		if _, err := saraFrame(s, 1); err == nil {
			t.Fatal("accepted invalid prompt")
		}
	}
	for _, s := range []string{"Pi-LLM ready sara-v1 ready 00000000", "Pi-LLM ready sara-v1 fat 00000000", "Pi-LLM ready prompt-v1"} {
		if err := d.saraWait(s, &sent); err == nil {
			t.Fatal("accepted unavailable model")
		}
	}
}

func TestSaraTiming(t *testing.T) {
	const sample = "pi-llm / sarashina2.2 290MB\nINPUT 9 500 2 8\nLAYER 4 6\nLAYER 4 12\nLAYER 4 18\nLAYER 4 24\nTOKEN 1 666 3f800000 3 3e800000 3000000\nLAYER 5 6\nLAYER 5 12\nLAYER 5 18\nLAYER 5 24\nTOKEN 2 2 3f800000 3 3e800000 5000000\nTEXT 猫\\x0a\nSTATS tokens=2 eos=1 first_us=3000000 decode_us=2000000 total_us=5000000 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=1 load_us=123\n[done]\n"
	for i, s := range []string{sample, strings.Replace(sample, "tokens=2", "tokens=3", 1), strings.Replace(sample, "us=3000000", "us=2100000", 1), strings.Replace(sample, "LAYER 5 12\n", "", 1), strings.Replace(sample, "eos=1", "eos=0", 1), strings.Replace(sample, "3e800000", "7fc00000", 1), strings.Replace(sample, "290MB", "bad", 1)} {
		var sent, out bytes.Buffer
		d := device{&sent, bufio.NewReaderSize(strings.NewReader(strings.ReplaceAll(s, "\n", "\r\n")), 16384)}
		r, err := d.saraGenerate(":6 猫\n", &out, true)
		if i > 0 {
			if err == nil {
				t.Fatalf("accepted bad response %d", i)
			}
			continue
		}
		if err != nil || r.rate() != 0.5 || r.text != "猫\n" || sent.String() != ":6 猫\n" {
			t.Fatal(r, err)
		}
	}
	r := saraResult{ids: []int{2}, first: 123, total: 123}
	if r.rate() != 0 {
		t.Fatal("no incremental step")
	}
	t.Run("bench sends only status checks and UTF-8 questions", func(t *testing.T) {
		var sent, out bytes.Buffer
		reply := saraReady + "\r\n" + strings.ReplaceAll(sample, "\n", "\r\n")
		d := device{&sent, bufio.NewReader(strings.NewReader(strings.Repeat(reply, 3)))}
		if err := saraBench(&d, &out); err != nil {
			t.Fatal(err)
		}
		const want = "!:6 日本の首都はどこですか。\n!:6 雪が降る季節といえば何ですか。\n!:6 一週間は何日ありますか。\n"
		if sent.String() != want || !strings.HasSuffix(out.String(), "OVERALL decode_tokens=3 decode_us=6000000 tok_s=0.500000\n") {
			t.Fatal(sent.String(), out.String())
		}
	})
	t.Run("stop on active throttling", func(t *testing.T) {
		var sent, out bytes.Buffer
		reply := saraReady + "\r\n" + strings.Replace(sample, "flags=0", "flags=1", 1)
		d := device{&sent, bufio.NewReader(strings.NewReader(reply))}
		if err := saraBench(&d, &out); err == nil || !strings.Contains(err.Error(), "throttling") || sent.String() != "!:6 日本の首都はどこですか。\n" {
			t.Fatal(err, sent.String())
		}
	})
	t.Run("prompt progress", func(t *testing.T) {
		var sent, out bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(sample))}
		if err := d.stream(":6 猫\n", &out); err != nil {
			t.Fatal(err)
		}
		if got := out.String(); strings.Count(got, "/24層") != 4 ||
			!strings.Contains(got, "入力 1〜4 / 4トークン   6/24層") ||
			!strings.Contains(got, "[1/6] 3.00 s") ||
			!strings.Contains(got, "猫\n\nfirst 3.000 s   decode 0.50000 tok/s   total 5.000 s") {
			t.Fatal(got)
		}
	})
	for _, invalid := range []string{
		strings.Replace(sample, "INPUT 9", "LAYER 0 6\nINPUT 9", 1),
		strings.Replace(sample, "TOKEN 1", "LAYER 4 6\nTOKEN 1", 1),
		strings.Replace(sample, "0000 3 ", "0000 666 ", 1),
		strings.Replace(sample, "0000 3 ", "0000 102400 ", 1),
	} {
		var sent, out bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(invalid))}
		if err := d.stream(":6 猫\n", &out); err == nil {
			t.Fatal("accepted invalid progress or runner")
		}
	}
}
