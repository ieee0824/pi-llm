package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var errQwenNotRunning = errors.New("Qwenが起動していません。make qwen-zero の後に --qwen --ram を使ってください")

const qwenBanner = "pi-llm / qwen2.5-coder 0.5B QW41"

func (s saraWindow) banner(line string) bool {
	if s == qwen4096 {
		return line == qwenBanner
	}
	return saraBanner(line)
}
func (s saraWindow) qwenFlags(args []string) ([]string, bool, bool, error) {
	if s != qwen4096 {
		return args, false, false, nil
	}
	rest, cpu, e := takeDevFlag(args, "--cpu")
	if e != nil {
		return nil, false, false, e
	}
	rest, trace, e := takeDevFlag(rest, "--trace")
	return rest, cpu, trace, e
}
func (s saraWindow) vocab() int {
	if s == qwen4096 {
		return 151665
	}
	return 102400
}
func (s saraWindow) pieceLimit() int {
	if s == qwen4096 {
		return 256
	}
	return 24
}
func (s saraWindow) eos(id int) bool {
	if s == qwen4096 {
		return id == 151643 || id == 151645
	}
	return id == 2
}
func (s saraWindow) validInput(ids []int) bool {
	n := len(ids)
	if s == qwen4096 {
		prefix := []int{151644, 8948, 198, 2610, 525, 1207, 16948, 11, 3465, 553, 54364, 14817, 13, 1446, 525, 264, 10950, 17847, 13, 151645, 198, 151644, 872}
		return n >= 29 && slices.Equal(ids[:len(prefix)], prefix) && slices.Equal(ids[n-5:], []int{151645, 198, 151644, 77091, 198})
	}
	return n >= 4 && ids[0] == 9 && ids[n-2] == 2 && ids[n-1] == 8
}
func qwenFrame(prompt string, limit int) (string, error) {
	if limit < 1 || limit > qwen4096.maxOutput() || prompt == "" || !utf8.ValidString(prompt) {
		return "", fmt.Errorf("Qwen requires UTF-8 and 1..%d output tokens", qwen4096.maxOutput())
	}
	p := norm.NFC.String(prompt)
	if len(p) > qwen4096.inputBytes() {
		return "", fmt.Errorf("Qwenの入力は正規化後に16,384バイトまでです")
	}
	return fmt.Sprintf(":%d %s\n", limit, hex.EncodeToString([]byte(p))), nil
}

func (d *device) qwenDiagnostic(w io.Writer) error {
	if n, e := io.WriteString(d, ":T\n"); e != nil {
		return e
	} else if n != 3 {
		return io.ErrShortWrite
	}
	var failure string
	rows, checks := 0, 0
	passed := false
	for i := 0; i < 20; i++ {
		line, e := saraReadLine(d.reader)
		if e != nil {
			return e
		}
		if i == 0 {
			if line != qwenBanner {
				return fmt.Errorf("unexpected Qwen firmware %q", line)
			}
			continue
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			return fmt.Errorf("empty Qwen check")
		}
		switch f[0] {
		case "FAULT", "ERROR":
			failure += line + " "
		case "QCHECK":
			var m, k, n, c int
			if _, e := fmt.Sscanf(line, "QCHECK %d %d %d %d", &m, &k, &n, &c); e != nil || m < 128 || m > 4096 || m%128 != 0 || (k != 896 && k != 4864) || n <= 0 || n > 16 || c <= checks || passed {
				return fmt.Errorf("invalid Qwen GPU check %q", line)
			}
			rows++
			checks = c
		case "QPASS":
			// The 768-row kernels also check the two residual tiles
			// and the two-position output projection.
			// Six-slot FFN tiles add 1,824 checks across three more shapes.
			complete := rows == 10 || (rows == 13 && checks == 13472) || (rows == 16 && checks == 15296)
			if len(f) != 3 || !complete || passed || f[1] != strconv.Itoa(checks) {
				return fmt.Errorf("incomplete GPU test %q", line)
			}
			bits, e := strconv.ParseUint(f[2], 16, 32)
			worst := math.Float32frombits(uint32(bits))
			if e != nil || !(worst >= 0 && worst <= 0.0002) {
				return fmt.Errorf("GPU error threshold exceeded")
			}
			fmt.Fprintf(w, "Qwen GPU照合 %d点、最大誤差 |差|/(1+|参照|) = %.3g\n", checks, worst)
			passed = true
		case "[done]":
			if !passed || failure != "" {
				return fmt.Errorf("Qwen GPU check failed (%s). Use --qwen --cpu for ARM", strings.TrimSpace(failure))
			}
			return nil
		default:
			return fmt.Errorf("unexpected Qwen self-test %q", line)
		}
	}
	return fmt.Errorf("Qwen GPU check did not terminate")
}

type qwenSample struct {
	enabled, random bool
	seed            uint32
	penalty, ngram  int // integer hundredths and order, zero when omitted
}

func parseQwenPenalty(raw string) (int, error) {
	whole, frac, dot := strings.Cut(raw, ".")
	bad := errors.New("--repeat-penalty requires 1.00..2.00 with up to two decimal places")
	if whole != "1" && whole != "2" || dot && (len(frac) == 0 || len(frac) > 2) || strings.Trim(frac, "0123456789") != "" {
		return 0, bad
	}
	n, err := strconv.Atoi(whole + (frac + "00")[:2])
	if err != nil || n > 200 {
		return 0, bad
	}
	return n, nil
}

func (s saraWindow) sampling(args []string) ([]string, qwenSample, error) {
	var opt qwenSample
	if s != qwen4096 {
		return args, opt, nil
	}
	rest := make([]string, 0, len(args))
	for len(args) > 0 {
		v := args[0]
		if v == "--" || !strings.HasPrefix(v, "--") {
			rest = append(rest, args...)
			break
		}
		args = args[1:]
		key, val, inline := strings.Cut(v, "=")
		if key == "--repeat-penalty" || key == "--repeat-ngram" {
			if !inline && len(args) > 0 {
				val, args = args[0], args[1:]
			}
			if key == "--repeat-penalty" {
				if opt.penalty != 0 {
					return nil, opt, errors.New("duplicate --repeat-penalty")
				}
				n, err := parseQwenPenalty(val)
				if err != nil {
					return nil, opt, err
				}
				opt.penalty = n
			} else {
				if opt.ngram != 0 || val != "1" && val != "4" {
					return nil, opt, errors.New("specify --repeat-ngram=1 or --repeat-ngram=4 once")
				}
				opt.ngram = int(val[0] - '0')
			}
			continue
		}
		if v == "--sample" || strings.HasPrefix(v, "--sample=") {
			if opt.enabled {
				return nil, opt, errors.New("duplicate --sample")
			}
			opt.enabled = true
			if v == "--sample" {
				opt.random = true
				continue
			}
			seed, e := strconv.ParseUint(strings.TrimPrefix(v, "--sample="), 10, 32)
			if e != nil {
				return nil, opt, fmt.Errorf("--sample=SEED requires a 32-bit unsigned decimal integer")
			}
			opt.seed = uint32(seed)
			continue
		}
		rest = append(rest, v)
		if v == "--length" && len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	if opt.ngram != 0 && opt.penalty == 0 {
		return nil, opt, errors.New("--repeat-ngram requires --repeat-penalty")
	}
	if opt.penalty != 0 {
		if opt.enabled {
			return nil, opt, errors.New("choose either --sample or --repeat-penalty")
		}
		if opt.ngram == 0 {
			opt.ngram = 1
		}
	}
	return rest, opt, nil
}

// New random seed per prompt, or use the requested reproducible seed.
func (o qwenSample) apply(frame string, w io.Writer) string {
	if o.penalty != 0 {
		fmt.Fprintf(w, "greedy repeat_penalty=%d.%02d repeat_ngram=%d history=output\n", o.penalty/100, o.penalty%100, o.ngram)
		return fmt.Sprintf(":%%%d%03d%s", o.ngram, o.penalty, frame[1:])
	}
	if !o.enabled {
		return frame
	}
	if o.random {
		var b [4]byte
		rand.Read(b[:])
		o.seed = binary.LittleEndian.Uint32(b[:])
	}
	fmt.Fprintf(w, "sample seed=%d temperature=0.7 top_k=20 top_p=0.8 repetition_penalty=1.05\n", o.seed)
	return fmt.Sprintf(":$%08x%s", o.seed, frame[1:])
}
