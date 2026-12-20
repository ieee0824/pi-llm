package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type example struct {
	Task, Answer string
	Facts        [][]int
	Question     []int
}

func cases() ([]example, error) {
	f, e := os.Open("ja/kin/test.jsonl")
	if e != nil {
		return nil, e
	}
	defer f.Close()
	var rows []example
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var r example
		if e = json.Unmarshal(scan.Bytes(), &r); e != nil {
			return nil, e
		}
		rows = append(rows, r)
	}
	if e = scan.Err(); e != nil {
		return nil, e
	}
	if len(rows) != 1728 {
		return nil, fmt.Errorf("expected 1728 cases, got %d", len(rows))
	}
	return rows, nil
}

func readReply(in *bufio.Reader, ping bool) (string, error) {
	var b strings.Builder
	for b.Len() < 16384 {
		s, e := in.ReadSlice('\n')
		if e != nil {
			return "", e
		}
		if b.Len() == 0 {
			header := "pi-llm / "
			if ping {
				header = "Pi-LLM ready "
			}
			i := bytes.Index(s, []byte(header))
			if i < 0 {
				continue
			}
			s = s[i:]
		}
		b.Write(s)
		if ping || string(s) == "[done]\r\n" {
			return b.String(), nil
		}
	}
	return "", fmt.Errorf("response too long")
}

func qemu(image string, fn func(io.Writer, *bufio.Reader) error) error {
	return qemuTimeout(image, 180*time.Second, fn)
}

func qemuTimeout(image string, timeout time.Duration, fn func(io.Writer, *bufio.Reader) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qemu-system-arm", "-M", "raspi0", "-display", "none", "-serial", "stdio", "-bios", image)
	cmd.Stderr = os.Stderr
	in, e := cmd.StdinPipe()
	if e != nil {
		return e
	}
	out, e := cmd.StdoutPipe()
	if e != nil {
		return e
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	e = fn(in, bufio.NewReaderSize(out, 16384))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return e
}
func testKin() error {
	rows, e := cases()
	if e != nil {
		return e
	}
	return qemu("build/kinpi/kernel.img", func(in io.Writer, out *bufio.Reader) error {
		check := func(req, expected string) error {
			if req != "" {
				if _, e := io.WriteString(in, req); e != nil {
					return e
				}
			}
			got, e := readReply(out, false)
			if e != nil {
				return e
			}
			if got != "pi-llm / ja-wm4k kin-v1\r\n"+expected+"\r\n[done]\r\n" {
				return fmt.Errorf("expected %s, got %q", expected, got)
			}
			return nil
		}
		if e := check("", "書斎"); e != nil {
			return e
		}
		req, e := kinPrompt([]string{"本:持ち主:太郎", "太郎:親:結衣", "結衣:場所:玄関"}, "本:持ち主:親:場所")
		if e != nil {
			return e
		}
		if e = check(req, "玄関"); e != nil {
			return e
		}
		for i, r := range rows {
			req, e := kinFrame(r.Facts, r.Question)
			if e != nil {
				return e
			}
			if e = check(req, r.Answer); e != nil {
				return fmt.Errorf("case %d: %w", i, e)
			}
		}
		fmt.Println("kin-v1 boot, custom, 1728/1728 OK")
		return nil
	})
}

var stats = regexp.MustCompile(`^\[stats tokens=([1-9][0-9]*) us=([1-9][0-9]*)\]$`)

func checkImage(image, prefix string) error {
	return qemu(image, func(_ io.Writer, out *bufio.Reader) error {
		data, e := readReply(out, false)
		if e != nil {
			return e
		}
		log := strings.TrimSuffix(image, filepath.Ext(image)) + ".log"
		if image == "build/boot/kernel.img" {
			log = "build/serial.log"
		}
		if e = os.WriteFile(log, []byte(data), 0644); e != nil {
			return e
		}
		fmt.Print(data)
		lines := strings.Split(data, "\r\n")
		folder := filepath.Base(filepath.Dir(image))
		name := map[string]string{"boot": "stories260K", "build": "stories260K", "ja": "ja-1M", "wm": "ja-wm", "fast": "ja-wm", "ten": "ja-wm10", "hundred": "ja-wm100", "merged": "ja-wm45", "pixel-a": "pixel-a"}[folder]
		if prefix == "bench" {
			_, err := benchTimes(data)
			return err
		}
		if !utf8.ValidString(data) || lines[0] != "pi-llm / "+name || !strings.HasPrefix(lines[1], prefix) || len(strings.TrimSuffix(strings.Join(lines[1:], "\r\n"), "\r\n[done]\r\n")) <= len(prefix) {
			return fmt.Errorf("unexpected output from %s", image)
		}
		if prefix == "検証" {
			s := strings.TrimPrefix(lines[1], prefix)
			if len(s) < 20 || strings.Trim(s, "+-") != "" || 10*strings.Count(s, "+") < 9*len(s) {
				return fmt.Errorf("FP32 vs INT8 mismatch")
			}
		} else if folder == "ten" || folder == "hundred" || folder == "merged" || folder == "pixel-a" {
			if !stats.MatchString(lines[2]) {
				return fmt.Errorf("invalid stats")
			}
		}
		return nil
	})
}
