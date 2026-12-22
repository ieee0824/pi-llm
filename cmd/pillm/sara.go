package main

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const saraReady = "Pi-LLM ready sara-v1 ready 96b9bf49"
const saraBytes = 290107570

func saraFrame(prompt string, limit int) (string, error) {
	if limit == 0 {
		limit = 6
	}
	if limit < 1 || limit > 1020 || len(prompt) == 0 || len(prompt) > 4096 || !utf8.ValidString(prompt) || strings.ContainsAny(prompt, "\r\n▁") {
		return "", fmt.Errorf("Sarashina accepts one UTF-8 line up to 4096 bytes and 1..1020 output tokens")
	}
	return fmt.Sprintf(":%d %s\n", limit, prompt), nil
}

// Poll only the status endpoint. No weights or tokenizer data travel via USB.
func (d *device) saraWait(reply string, status io.Writer) error {
	until := time.Now().Add(30 * time.Minute)
	last := ""
	for {
		line := strings.TrimSpace(reply)
		if line == saraReady {
			return nil
		}
		f := strings.Fields(line)
		if len(f) != 5 || strings.Join(f[:3], " ") != "Pi-LLM ready sara-v1" {
			return fmt.Errorf("expected Sarashina 290 MB, got %q", line)
		}
		value, err := strconv.ParseUint(f[4], 16, 32)
		if err != nil {
			return fmt.Errorf("invalid device status %q", line)
		}
		var message string
		switch f[3] {
		case "boot", "checking":
			message = f[3]
		case "loading":
			message = fmt.Sprintf("SD %.1f / %.1f MB", float64(value)/1e6, float64(saraBytes)/1e6)
		case "busy":
			return fmt.Errorf("Pi is busy at token %d", value)
		default:
			return fmt.Errorf("Pi rejected the model or reported a boot error: %s", line)
		}
		if time.Now().After(until) {
			return fmt.Errorf("SD load timeout at %s", message)
		}
		if message != last {
			fmt.Fprintln(status, message)
			last = message
		}
		time.Sleep(2 * time.Second)
		reply, err = d.exchange("!")
		if err != nil {
			return err
		}
	}
}

type saraResult struct {
	inputs, ids                           []int
	text                                  string
	first, decode, total, wall, firstWall uint64
	flags                                 uint64
	profiles                              []saraProfile
	boostError                            uint64
}

func (r saraResult) rate() float64 {
	if len(r.ids) < 2 || r.decode == 0 {
		return 0
	}
	return 1e6 * float64(len(r.ids)-1) / float64(r.decode)
}

func saraOutput(s string) (string, error) {
	var b strings.Builder
	for len(s) > 0 {
		if s[0] != '\\' {
			b.WriteByte(s[0])
			s = s[1:]
			continue
		}
		if len(s) < 4 || s[1] != 'x' {
			return "", fmt.Errorf("bad text escape")
		}
		n, err := strconv.ParseUint(s[2:4], 16, 8)
		if err != nil {
			return "", err
		}
		b.WriteByte(byte(n))
		s = s[4:]
	}
	return strings.ToValidUTF8(b.String(), "�"), nil
}

func (r *saraResult) stats(line string, limit int) error {
	values := map[string]uint64{}
	for _, f := range strings.Fields(line)[1:] {
		k, v, ok := strings.Cut(f, "=")
		n, e := strconv.ParseUint(v, 10, 64)
		if _, dup := values[k]; !ok || e != nil || dup {
			return fmt.Errorf("bad stats %q", line)
		}
		values[k] = n
	}
	for _, key := range []string{"tokens", "eos", "first_us", "decode_us", "total_us", "run_arm", "end_arm", "idle_arm", "boost_error", "flags", "load_us", "sd_mode"} {
		if _, ok := values[key]; !ok {
			return fmt.Errorf("missing %s in timing report", key)
		}
	}
	n := len(r.ids)
	if n == 0 || uint64(n) != values["tokens"] || n > limit || values["eos"] > 1 || (values["eos"] == 1) != (r.ids[n-1] == 2) || (n != limit && values["eos"] == 0) {
		return fmt.Errorf("token count or EOS mismatch")
	}
	r.decode = values["decode_us"]
	r.flags = values["flags"]
	r.boostError = values["boost_error"]
	if r.first == 0 || r.total < r.first || r.first != values["first_us"] || r.total != values["total_us"] || r.total-r.first != r.decode || (n > 1 && r.decode == 0) {
		return fmt.Errorf("inconsistent device timer")
	}
	return nil
}

func (d *device) saraGenerate(frame string, w io.Writer, trace bool) (saraResult, error) {
	var r saraResult
	length, _, ok := strings.Cut(frame, " ")
	length = strings.TrimPrefix(length, ":")
	var mode string
	if len(length) >= 2 && length[0] >= 'A' && length[0] <= 'F' {
		mode, length = length[:1], length[1:]
	}
	limit, e := strconv.Atoi(length)
	if !ok || e != nil || limit < 1 || limit > 1020 {
		return r, fmt.Errorf("invalid request")
	}
	start := time.Now()
	if _, e := io.WriteString(d, frame); e != nil {
		return r, e
	}
	var header, gotText, gotStats bool
	var dataErr string
	layers, pos := 0, 0
	for i := 0; i < 12000; i++ {
		raw, e := d.reader.ReadSlice('\n')
		if e != nil {
			return r, e
		}
		line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
		if trace {
			fmt.Fprintln(w, line)
		}
		if !header {
			if line != "pi-llm / sarashina2.2 290MB" {
				return r, fmt.Errorf("unexpected firmware %q", line)
			}
			header = true
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			return r, fmt.Errorf("empty serial line")
		}
		switch fields[0] {
		case "FAULT":
			dataErr = line
		case "ERROR":
			dataErr = strings.TrimSpace(dataErr + " " + line)
		case "INPUT":
			if len(r.inputs) != 0 || len(fields) < 5 || len(fields) > 1025 {
				return r, fmt.Errorf("bad input")
			}
			for _, s := range fields[1:] {
				id, e := strconv.Atoi(s)
				if e != nil || id < 0 || id >= 102400 {
					return r, fmt.Errorf("invalid input ID")
				}
				r.inputs = append(r.inputs, id)
			}
			n := len(r.inputs)
			if r.inputs[0] != 9 || r.inputs[n-2] != 2 || r.inputs[n-1] != 8 || n+limit > 1024 {
				return r, fmt.Errorf("invalid chat framing")
			}
			if !trace {
				fmt.Fprintf(w, "入力 %dトークンを処理中（CPU）\n", n)
			}
		case "LAYER":
			if len(fields) != 3 || pos >= len(r.inputs)+len(r.ids) || len(r.ids) >= limit || gotText {
				return r, fmt.Errorf("incomplete progress")
			}
			to, e1 := strconv.Atoi(fields[1])
			l, e2 := strconv.Atoi(fields[2])
			if layers == 24 {
				layers = 0
			}
			if e1 != nil || e2 != nil || to != min(pos+16, len(r.inputs)+len(r.ids)) || l != layers+6 || l > 24 {
				return r, fmt.Errorf("unexpected layer %q", line)
			}
			layers = l
			if !trace && len(r.ids) == 0 {
				fmt.Fprintf(w, "  入力 %d〜%d / %dトークン   %d/24層\n", pos+1, to, len(r.inputs), l)
			}
			if l == 24 {
				pos = to
			}
		case "PROFILE":
			if mode == "" || len(r.profiles) != len(r.ids) || layers != 24 || gotText {
				return r, fmt.Errorf("unexpected profile %q", line)
			}
			profile, err := parseSaraProfile(fields, mode, len(r.ids)+1, len(r.inputs))
			if err != nil {
				return r, err
			}
			r.profiles = append(r.profiles, profile)
		case "TOKEN":
			if mode != "" && len(r.profiles) != len(r.ids)+1 {
				return r, fmt.Errorf("missing timing profile for %s", mode)
			}
			if len(fields) != 7 || layers != 24 || pos != len(r.inputs)+len(r.ids) || len(r.ids) >= limit || gotText {
				return r, fmt.Errorf("unexpected token %q", line)
			}
			num, e1 := strconv.Atoi(fields[1])
			id, e2 := strconv.Atoi(fields[2])
			us, e3 := strconv.ParseUint(fields[6], 10, 64)
			runner, e4 := strconv.Atoi(fields[4])
			if e1 != nil || e2 != nil || e3 != nil || e4 != nil || num != len(r.ids)+1 || id < 0 || id >= 102400 || runner < 0 || runner >= 102400 || runner == id || us <= r.total {
				return r, fmt.Errorf("bad token or timer %q", line)
			}
			for _, h := range []string{fields[3], fields[5]} {
				v, e := strconv.ParseUint(h, 16, 32)
				z := float64(math.Float32frombits(uint32(v)))
				if e != nil || math.IsNaN(z) || math.IsInf(z, 0) {
					return r, fmt.Errorf("bad logit")
				}
			}
			if num == 1 {
				r.first = us
				r.firstWall = uint64(time.Since(start).Microseconds())
			}
			r.total = us
			r.ids = append(r.ids, id)
			if !trace {
				fmt.Fprintf(w, "[%d/%d] %.2f s\n", num, limit, float64(us)/1e6)
			}
		case "TEXT":
			if gotText || len(r.ids) == 0 || !strings.HasPrefix(line, "TEXT ") {
				return r, fmt.Errorf("bad output")
			}
			r.text, e = saraOutput(strings.TrimPrefix(line, "TEXT "))
			if e != nil {
				return r, e
			}
			gotText = true
		case "STATS":
			if gotStats || !gotText {
				return r, fmt.Errorf("bad stats ordering")
			}
			if e := r.stats(line, limit); e != nil {
				return r, e
			}
			gotStats = true
		case "[done]":
			r.wall = uint64(time.Since(start).Microseconds())
			if dataErr != "" {
				return r, fmt.Errorf("%s", dataErr)
			}
			if !gotStats {
				return r, fmt.Errorf("missing timing report")
			}
			speed := "n/a"
			if len(r.ids) > 1 {
				speed = fmt.Sprintf("%.5f", r.rate())
			}
			if trace {
				fmt.Fprintf(w, "RESULT tokens=%d first_us=%d decode_us=%d total_us=%d wall_first_us=%d wall_us=%d tok_s=%s text=%q\n", len(r.ids), r.first, r.decode, r.total, r.firstWall, r.wall, speed, r.text)
			} else {
				fmt.Fprintf(w, "%s\nfirst %.3f s   decode %s tok/s   total %.3f s\n", r.text, float64(r.first)/1e6, speed, float64(r.total)/1e6)
			}
			return r, nil
		default:
			return r, fmt.Errorf("unexpected line %q", line)
		}
	}
	return r, fmt.Errorf("response too long")
}

func saraBench(d *device, w io.Writer) error {
	questions := []string{"日本の首都はどこですか。", "雪が降る季節といえば何ですか。", "一週間は何日ありますか。"}
	var steps int
	var us uint64
	for i, prompt := range questions {
		ready, e := d.exchange("!")
		if e != nil {
			return e
		}
		if e = d.saraWait(ready, w); e != nil {
			return e
		}
		frame, e := saraFrame(prompt, 6)
		if e != nil {
			return e
		}
		fmt.Fprintf(w, "REQUEST %d %q\n", i+1, prompt)
		r, e := d.saraGenerate(frame, w, true)
		if e != nil {
			return e
		}
		if r.flags != 0xffffffff && r.flags&0xf != 0 {
			return fmt.Errorf("active throttling flags 0x%x", r.flags)
		}
		steps += len(r.ids) - 1
		us += r.decode
	}
	if us == 0 {
		return fmt.Errorf("no incremental tokens")
	}
	fmt.Fprintf(w, "OVERALL decode_tokens=%d decode_us=%d tok_s=%.6f\n", steps, us, 1e6*float64(steps)/float64(us))
	return nil
}
