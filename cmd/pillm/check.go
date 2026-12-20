package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// checkStories expects the initial saved generation from a freshly booted Pi.
func checkStories(d *device, base string) error {
	ping, e := d.exchange("!")
	if e != nil {
		return e
	}
	model, e := modelFor(ping)
	if e != nil {
		return e
	}
	name := map[string]string{"wm": "ja-wm", "ten": "ja-wm10", "hundred": "ja-wm100", "merged": "ja-wm45", "pixel-a": "pixel-a"}[model]
	if name == "" || model != "wm" && !strings.Contains(ping, "stats-v1") {
		return fmt.Errorf("unsupported firmware %q", ping)
	}
	v, e := vocabulary(model)
	if e != nil {
		return e
	}
	dir := base + "/" + model
	if e = os.MkdirAll(dir, 0755); e != nil {
		return e
	}
	dest, e := os.MkdirTemp(dir, "check-")
	if e != nil {
		return e
	}
	fmt.Println(dest)
	prompts := []string{v.prompt, "ある日、黒猫は", "昔々、あるところに、宇宙飛行士がいました。ある日、", "ある日、小さなロボットは新しいコンピューターを組み立てました。", "北海道に住むプログラマーは"}
	if model == "wm" {
		prompts = prompts[:3]
	}
	total, chars, micros := 0, 0, 0
	for i, prompt := range prompts {
		req := "?"
		if i > 0 {
			req, e = promptFrame(model, prompt)
			if e != nil {
				return e
			}
		}
		start := time.Now()
		reply, e := d.exchange(req)
		if e != nil {
			return e
		}
		elapsed := time.Since(start)
		a := strings.Split(reply, "\r\n")
		expected := 5
		if model == "wm" {
			expected = 4
		}
		if len(a) != expected || a[0] != "pi-llm / "+name || !strings.HasPrefix(a[1], prompt) || len(a[1]) <= len(prompt) || !utf8.ValidString(a[1]) {
			return fmt.Errorf("unexpected reply for %s, restart the Pi before testing", prompt)
		}
		c := utf8.RuneCountInString(a[1]) - utf8.RuneCountInString(prompt)
		if model != "wm" {
			m := stats.FindStringSubmatch(a[2])
			if len(m) != 3 {
				return fmt.Errorf("invalid stats")
			}
			t, e := strconv.Atoi(m[1])
			if e != nil {
				return e
			}
			us, e := strconv.Atoi(m[2])
			if e != nil {
				return e
			}
			limit := 2
			if model == "ten" {
				limit = 6
			}
			if t > c || c > t*limit {
				return fmt.Errorf("invalid token count")
			}
			fmt.Printf("%d tokens, %d chars, %d us\n", t, c, us)
			if i > 0 {
				total += t
				chars += c
				micros += us
			}
		}
		if i == 0 {
			b, e := os.ReadFile(dir + "/kernel.log")
			if e == nil {
				lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
				if len(lines) < 2 || lines[1] != a[1] {
					return fmt.Errorf("different QEMU boot text")
				}
			} else if !os.IsNotExist(e) {
				return e
			}
		} else {
			again, e := d.exchange("?")
			if e != nil {
				return e
			}
			if again != reply {
				return fmt.Errorf("replay mismatch")
			}
		}
		fmt.Printf("%s (%s)\n", a[1], elapsed)
		if e = os.WriteFile(fmt.Sprintf("%s/%d.txt", dest, i), []byte(reply), 0644); e != nil {
			return e
		}
	}
	if micros > 0 {
		fmt.Printf("Total %.2f tok/s, %.2f chars/s\n", float64(total)*1e6/float64(micros), float64(chars)*1e6/float64(micros))
	}
	return nil
}
