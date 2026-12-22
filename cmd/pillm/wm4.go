package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var wm4Names = [...]string{"", "Q4", "Q4-row", "W50", "W50-fm"}

type wm4Reply struct {
	Text, Fingerprint, Clocks string
	Micros                    int
}

func parseWM4(reply, prefix string, id int) (wm4Reply, error) {
	var m wm4Reply
	lines := strings.Split(reply, "\r\n")
	if id < 1 || id >= len(wm4Names) || !utf8.ValidString(reply) ||
		len(lines) != 7 || lines[0] != "pi-llm / ja-wm100" ||
		!strings.HasPrefix(lines[1], prefix) || lines[1] == prefix ||
		lines[5] != "[done]" || lines[6] != "" || !strings.HasPrefix(lines[4], "clocks hi=") {
		return m, fmt.Errorf("bad WM4 reply %q", reply)
	}
	match := stats.FindStringSubmatch(lines[2])
	tag := fmt.Sprintf("wm4 id=%d logits=", id)
	if len(match) != 3 || match[1] != "16" || !strings.HasPrefix(lines[3], tag) {
		return m, fmt.Errorf("wrong WM4 benchmark or length: %q", reply)
	}
	us, err := strconv.Atoi(match[2])
	if err != nil {
		return m, err
	}
	fp := strings.TrimPrefix(lines[3], tag)
	if _, err = strconv.ParseUint(fp, 10, 32); err != nil {
		return m, err
	}
	return wm4Reply{lines[1], fp, lines[4], us}, nil
}

func wm4Pair(r [5]wm4Reply, i int) error {
	if r[i].Fingerprint == "" || r[i].Text == "" || r[i].Fingerprint != r[i+1].Fingerprint || r[i].Text != r[i+1].Text {
		return fmt.Errorf("changed output: %s / %s", wm4Names[i], wm4Names[i+1])
	}
	return nil
}

func wm4Match(r [5]wm4Reply) error {
	for _, i := range []int{1, 3} {
		if err := wm4Pair(r, i); err != nil {
			return err
		}
	}
	return nil
}

func verifyWM4Image(image string) error {
	return qemuTimeout(image, 150*time.Second, func(_ io.Writer, out *bufio.Reader) error {
		var r [5]wm4Reply
		for i := 1; i <= 4; i++ {
			s, err := readReply(out, false)
			if err != nil {
				return err
			}
			fmt.Print(s)
			r[i], err = parseWM4(s, "吾輩は猫である。", i)
			if err != nil {
				return err
			}
		}
		tail, err := readReply(out, false)
		if err != nil {
			return err
		}
		if tail != "pi-llm / wm4\r\nnormal prompt restored\r\n[done]\r\n" {
			return fmt.Errorf("prompt not restored")
		}
		return wm4Match(r)
	})
}

var wm4Trials = []struct{ prefix, order string }{
	{"ある日、黒猫は", "1243"},
	{"北海道に住むプログラマーは", "2314"},
	{"吾輩は猫である。", "3421"},
	{"海の向こうから一通の手紙が届いた。", "4132"},
}

func wm4Bench(d *device) error {
	ready, err := d.exchange("!")
	if err != nil {
		return err
	}
	model, err := modelFor(ready)
	if err != nil || model != "hundred" || !slices.Contains(strings.Fields(ready), "wm4-v1") {
		return fmt.Errorf("need the WM4 comparison firmware, got %q", ready)
	}
	root := "build/hundred-compression"
	if err = os.MkdirAll(root, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(root, "pi-*.csv")
	if err != nil {
		return err
	}
	defer file.Close()
	t := csv.NewWriter(file)
	if err = t.Write([]string{"round", "order", "model", "prompt", "text", "logit_fingerprint", "tokens", "generation_us", "wall_us", "clocks"}); err != nil {
		return err
	}
	fmt.Printf("log %s\n", file.Name())
	for i, v := range wm4Trials {
		frame, err := promptFrame("hundred", v.prefix)
		if err != nil {
			return err
		}
		var r [5]wm4Reply
		for k, j := range v.order {
			id := int(j - '0')
			request := fmt.Sprintf(":9b%02x%s", id, frame[1:])
			start := time.Now()
			s, err := d.exchange(request)
			wall := time.Since(start)
			if err != nil {
				return err
			}
			m, err := parseWM4(s, v.prefix, id)
			if err != nil {
				return err
			}
			r[id] = m
			if err = t.Write([]string{strconv.Itoa(i + 1), strconv.Itoa(k + 1), wm4Names[id], v.prefix, m.Text, m.Fingerprint, "16", strconv.Itoa(m.Micros), strconv.FormatInt(wall.Microseconds(), 10), m.Clocks}); err != nil {
				return err
			}
			t.Flush()
			if err = t.Error(); err != nil {
				return err
			}
			fmt.Printf("prompt %d/%d %s %.3f s  %.3f tok/s  %s  %s\n", i+1, k+1, wm4Names[id], float64(m.Micros)/1e6, 16e6/float64(m.Micros), m.Fingerprint, m.Clocks)
		}
		if err = wm4Match(r); err != nil {
			return err
		}
		fmt.Printf("matched Q4 %s\nmatched W50 %s\n", r[1].Text, r[3].Text)
	}
	return file.Sync()
}
