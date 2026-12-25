package main

import (
	"errors"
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

var errSaraContext = errors.New("ERROR context")

// Direct variants share a layout, but each firmware advertises the
// particular mode it implements. All of them require the QPU self-test.
const (
	saraScaleModes  = "NOPQSUVWXYZ"
	saraDirectModes = "JKLM" + saraScaleModes
	saraGPUModes    = "BCEGHI" + saraDirectModes
	saraModes       = "ABCDEFGHI" + saraDirectModes
)

func saraBanner(line string) bool {
	return line == "pi-llm / sarashina2.2 290MB" || line == "pi-llm / sarashina2.2 SFM2"
}

// A zero-value window keeps the original wire limits. Only dev9 advertises
// the wider tokenizer buffers and K8V7 attention cache.
type saraWindow uint8

const (
	saraBase saraWindow = iota
	saraKV2048
	qwen4096
)

func (s saraWindow) tokens() int {
	if s == qwen4096 {
		return 4096
	}
	if s == saraKV2048 {
		return 2048
	}
	return 1024
}

func (s saraWindow) inputBytes() int {
	if s == saraKV2048 || s == qwen4096 {
		return 16384
	}
	return 4096
}

// At least one piece and three control tokens are consumed by the prompt.
func (s saraWindow) maxOutput() int {
	if s == qwen4096 {
		return s.tokens() - 30
	}
	return s.tokens() - 4
}

func saraFrame(prompt string, limit int) (string, error) {
	return saraBase.frame(prompt, limit)
}

func (s saraWindow) frame(prompt string, limit int) (string, error) {
	if limit == 0 {
		limit = 6
	}
	if s == qwen4096 {
		return qwenFrame(prompt, limit)
	}
	if limit < 1 || limit > s.maxOutput() || len(prompt) == 0 || len(prompt) > s.inputBytes() || !utf8.ValidString(prompt) || strings.ContainsAny(prompt, "\r\n▁") {
		return "", fmt.Errorf("Sarashina accepts one UTF-8 line up to %d bytes and 1..%d output tokens", s.inputBytes(), s.maxOutput())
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
		if len(f) != 5 || f[0] != "Pi-LLM" || f[1] != "ready" || (f[2] != "sara-v1" && !devProtocol(f[2])) {
			return fmt.Errorf("expected Sarashina, got %q", line)
		}
		value, err := strconv.ParseUint(f[4], 16, 32)
		if err != nil {
			return fmt.Errorf("invalid device status %q", line)
		}
		var message string
		switch f[3] {
		case "ready":
			if !devProtocol(f[2]) || len(f[4]) != 8 {
				return fmt.Errorf("unexpected model %q", line)
			}
			return nil
		case "boot", "checking", "packing":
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
	reused                                int
	inputs, ids                           []int
	text                                  string
	first, decode, total, wall, firstWall uint64
	flags                                 uint64
	profiles                              []saraProfile
	boostError                            uint64
	repeatX100, repeatN                   uint64 // requested response settings, zero for legacy frames
}

func (r saraResult) rate() float64 {
	if len(r.ids) < 2 || r.decode == 0 {
		return 0
	}
	return 1e6 * float64(len(r.ids)-1) / float64(r.decode)
}

func saraTextBytes(s string) (string, error) {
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
	return b.String(), nil
}

func (r *saraResult) stats(line string, limit int) error { return r.statsFor(line, limit, saraBase) }
func (r *saraResult) statsFor(line string, limit int, window saraWindow) error {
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
	if window == qwen4096 {
		factor, hasFactor := values["repeat_x100"]
		order, hasOrder := values["repeat_n"]
		if r.repeatX100 != 0 {
			if factor != r.repeatX100 || order != r.repeatN {
				return fmt.Errorf("Qwen repetition penalty mismatch (got %d/%d, expected %d/%d)", factor, order, r.repeatX100, r.repeatN)
			}
		} else if (hasFactor || hasOrder) && (factor != 100 || order != 1) {
			return fmt.Errorf("unexpected Qwen repetition penalty in timing report")
		}
	}
	n := len(r.ids)
	if n == 0 || uint64(n) != values["tokens"] || n > limit || values["eos"] > 1 || (values["eos"] == 1) != window.eos(r.ids[n-1]) || (n != limit && values["eos"] == 0) {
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
	return d.saraGenerateWindow(frame, w, trace, saraBase)
}

func (d *device) saraGenerateWindow(frame string, w io.Writer, trace bool, window saraWindow) (saraResult, error) {
	var r saraResult
	length, prompt, ok := strings.Cut(frame, " ")
	length = strings.TrimPrefix(length, ":")
	length, stream := strings.CutPrefix(length, "~")
	length, reuse := strings.CutPrefix(length, "@")
	if reuse {
		if !stream || len(length) < 17 {
			return r, fmt.Errorf("invalid session")
		}
		if key, err := strconv.ParseUint(length[:16], 16, 64); err != nil || key == 0 {
			return r, fmt.Errorf("invalid session")
		}
		length = length[16:]
	}
	var gotPrefix bool
	pieces := saraPieces{window: window}
	display := w
	if trace {
		display = io.Discard
	}
	var mode string
	if len(length) >= 2 && strings.IndexByte(saraModes, length[0]) >= 0 {
		mode, length = length[:1], length[1:]
	}
	if window == qwen4096 && strings.HasPrefix(length, "%") {
		if len(length) < 6 || length[1] != '1' && length[1] != '4' {
			return r, fmt.Errorf("invalid Qwen penalty")
		}
		n, err := strconv.ParseUint(length[2:5], 10, 16)
		if err != nil || n < 100 || n > 200 {
			return r, fmt.Errorf("invalid Qwen penalty")
		}
		r.repeatX100, r.repeatN = n, uint64(length[1]-'0')
		length = length[5:]
	} else if window == qwen4096 && strings.HasPrefix(length, "$") {
		if len(length) < 10 {
			return r, fmt.Errorf("invalid Qwen seed")
		}
		if _, err := strconv.ParseUint(length[1:9], 16, 32); err != nil {
			return r, fmt.Errorf("invalid Qwen seed")
		}
		length = length[9:]
	}
	limit, e := strconv.Atoi(length)
	wireLimit := window.inputBytes()
	if window == qwen4096 {
		wireLimit *= 2
	}
	if !ok || e != nil || limit < 1 || limit > window.maxOutput() || len(strings.TrimSuffix(prompt, "\n")) > wireLimit {
		return r, fmt.Errorf("invalid request")
	}
	start := time.Now()
	if n, e := io.WriteString(d, frame); e != nil {
		return r, e
	} else if n != len(frame) {
		return r, io.ErrShortWrite
	}
	var header, gotText, gotStats bool
	var dataErr string
	layers, pos := 0, 0
	// At most four layer records, PROFILE, TOKEN and PIECE per position,
	// plus the fixed framing and status records.
	for i := 0; i < 7*window.tokens()+16; i++ {
		line, e := readRecord(d.reader, window.tokens()*window.pieceLimit()*4+128)
		if e != nil {
			return r, e
		}
		if trace {
			fmt.Fprintln(w, line)
		}
		if !header {
			if !window.banner(line) {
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
			if len(r.inputs) != 0 || len(fields) < 5 || len(fields) > window.tokens()+1 {
				return r, fmt.Errorf("bad input")
			}
			for _, s := range fields[1:] {
				id, e := strconv.Atoi(s)
				if e != nil || id < 0 || id >= window.vocab() {
					return r, fmt.Errorf("invalid input ID")
				}
				r.inputs = append(r.inputs, id)
			}
			n := len(r.inputs)
			if !window.validInput(r.inputs) || n+limit > window.tokens() {
				return r, fmt.Errorf("invalid chat framing")
			}
			if !trace {
				engine := "CPU"
				if mode != "" && strings.Contains(saraGPUModes, mode) {
					engine = "CPU+GPU " + mode
				}
				fmt.Fprintf(w, "入力 %dトークンを処理中（%s）\n", n, engine)
			}
		case "PREFIX":
			if !reuse || gotPrefix || len(fields) != 2 || len(r.inputs) == 0 || layers != 0 || len(r.ids) != 0 {
				return r, fmt.Errorf("unexpected prefix")
			}
			n, err := strconv.Atoi(fields[1])
			if err != nil || n < 0 || n == 1 || n >= len(r.inputs) {
				return r, fmt.Errorf("invalid prefix length")
			}
			r.reused, pos, gotPrefix = n, n, true
			if !trace && n > 0 {
				fmt.Fprintf(w, "冒頭の%dトークンを再利用します。\n", n)
			}
		case "LAYER":
			if reuse != gotPrefix || len(fields) != 3 || pos >= len(r.inputs)+len(r.ids) || len(r.ids) >= limit || gotText {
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
			if !trace && !stream && len(r.ids) == 0 {
				fmt.Fprintf(w, "  入力 %d〜%d / %dトークン   %d/24層\n", pos+1, to, len(r.inputs), l)
			}
			if l == 24 {
				pos = to
				// Time to first output grows with the input. For long
				// prompts, show completed prefill batches while waiting.
				// Never interleave status lines with streamed answer pieces.
				if !trace && stream && len(r.ids) == 0 && to < len(r.inputs) {
					fmt.Fprintf(w, "  入力 %d/%dトークンを処理しました。\n", to, len(r.inputs))
				}
			}
		case "PROFILE":
			if mode == "" || len(r.profiles) != len(r.ids) || layers != 24 || gotText {
				return r, fmt.Errorf("unexpected profile %q", line)
			}
			profile, err := parseSaraProfileAt(fields, mode, len(r.ids)+1, len(r.inputs), r.reused)
			if err != nil {
				return r, err
			}
			r.profiles = append(r.profiles, profile)
		case "PIECE":
			if !stream || gotText {
				return r, fmt.Errorf("unexpected piece")
			}
			if e := pieces.accept(display, fields, r.ids); e != nil {
				return r, e
			}
		case "TOKEN":
			if stream && pieces.count != len(r.ids) {
				return r, fmt.Errorf("missing previous token piece")
			}
			if window != qwen4096 && mode != "" && len(r.profiles) != len(r.ids)+1 {
				return r, fmt.Errorf("missing timing profile for %s", mode)
			}
			if len(fields) != 7 || layers != 24 || pos != len(r.inputs)+len(r.ids) || len(r.ids) >= limit || gotText {
				return r, fmt.Errorf("unexpected token %q", line)
			}
			num, e1 := strconv.Atoi(fields[1])
			id, e2 := strconv.Atoi(fields[2])
			us, e3 := strconv.ParseUint(fields[6], 10, 64)
			runner, e4 := strconv.Atoi(fields[4])
			if e1 != nil || e2 != nil || e3 != nil || e4 != nil || num != len(r.ids)+1 || id < 0 || id >= window.vocab() || runner < 0 || runner >= window.vocab() || runner == id || us <= r.total {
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
			if !trace && !stream {
				fmt.Fprintf(w, "[%d/%d] %.2f s\n", num, limit, float64(us)/1e6)
			}
		case "TEXT":
			if gotText || len(r.ids) == 0 || !strings.HasPrefix(line, "TEXT ") {
				return r, fmt.Errorf("bad output")
			}
			raw, e := saraTextBytes(strings.TrimPrefix(line, "TEXT "))
			if e != nil {
				return r, e
			}
			if stream {
				if e := pieces.verify(display, len(r.ids), raw); e != nil {
					return r, e
				}
			}
			r.text = strings.ToValidUTF8(raw, "�")
			gotText = true
		case "STATS":
			if gotStats || !gotText {
				return r, fmt.Errorf("bad stats ordering")
			}
			if e := r.statsFor(line, limit, window); e != nil {
				return r, e
			}
			gotStats = true
		case "[done]":
			r.wall = uint64(time.Since(start).Microseconds())
			// Only a complete, otherwise empty context rejection is safe
			// to recover from. Never retry a lost or partial command.
			if i == 2 && line == "[done]" && dataErr == errSaraContext.Error() {
				return r, errSaraContext
			}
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
				if !stream {
					fmt.Fprint(w, saraTerminal(r.text))
				}
				fmt.Fprintf(w, "\nfirst %.3f s   decode %s tok/s   total %.3f s\n", float64(r.first)/1e6, speed, float64(r.total)/1e6)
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
