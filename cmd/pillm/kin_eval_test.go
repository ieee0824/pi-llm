package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestKinCheckpointReplay(t *testing.T) {
	root(t)
	q := newPredictor()
	for _, exp := range []string{"kin", "mix4"} {
		f, e := os.Open("ja/" + exp + "/test.jsonl")
		if e != nil {
			t.Fatal(e)
		}
		scan := bufio.NewScanner(f)
		for i := 0; i < 1728; i++ {
			if !scan.Scan() {
				t.Fatal("truncated scenes")
			}
			if i%144 != 0 {
				continue
			}
			var x example
			if e = json.Unmarshal(scan.Bytes(), &x); e != nil {
				t.Fatal(e)
			}
			mode := "correct"
			if exp == "mix4" {
				mode = "D"
			}
			y, e := q(exp, "41", mode, x.Facts, x.Question)
			if e != nil || words[y] != x.Answer {
				t.Fatal(exp, i, y, e)
			}
		}
		f.Close()
	}
}

func TestCheckStories(t *testing.T) {
	root(t)
	for _, model := range []string{"wm", "ten", "hundred", "merged"} {
		v, e := vocabulary(model)
		if e != nil {
			t.Fatal(e)
		}
		name := map[string]string{"wm": "ja-wm", "ten": "ja-wm10", "hundred": "ja-wm100", "merged": "ja-wm45"}[model]
		version := "prompt-v1"
		if v.width == 4 {
			version = "prompt-v2"
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Pi-LLM ready %s %s stats-v1\r\n", version, name)
		prompts := []string{v.prompt, "ある日、黒猫は", "昔々、あるところに、宇宙飛行士がいました。ある日、", "ある日、小さなロボットは新しいコンピューターを組み立てました。", "北海道に住むプログラマーは"}
		if model == "wm" {
			prompts = prompts[:3]
		}
		for i, prompt := range prompts {
			stats := "[stats tokens=1 us=500]\r\n"
			if model == "wm" {
				stats = ""
			}
			reply := "pi-llm / " + name + "\r\n" + prompt + "。\r\n" + stats + "[done]\r\n"
			b.WriteString(reply)
			if i > 0 {
				b.WriteString(reply)
			}
		}
		var tx bytes.Buffer
		d := device{&tx, bufio.NewReader(strings.NewReader(b.String()))}
		if e = checkStories(&d, t.TempDir()); e != nil {
			t.Fatal(e)
		}
		if !strings.HasPrefix(tx.String(), "!?") || strings.Count(tx.String(), "?") != len(prompts) {
			t.Fatal(tx.String())
		}
	}
}
