package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The SD loader (dev1) and the first RAM-only builds (dev2) both
// implement E. They have no capability request or verified-state bit.
type devCapabilities struct {
	mode                                string
	checked                             bool
	armBytes                            uint32
	layout                              string
	packUS, verifyUS, low, high, digest uint32
}

func parseDevCaps(line string) (devCapabilities, error) {
	var c devCapabilities
	f := strings.Fields(line)
	bad := fmt.Errorf("unexpected capabilities %q", line)
	if (len(f) != 6 && len(f) != 11) || f[0] != "DEV" || f[1] != "caps" || (f[3] != "0" && f[3] != "1") {
		return c, bad
	}
	n, err := strconv.ParseUint(f[4], 16, 32)
	if len(f[4]) != 8 || err != nil || n != 0 && (n < 384<<20 || n > 512<<20 || n%(1<<20) != 0) {
		return c, bad
	}
	c = devCapabilities{mode: f[2], checked: f[3] == "1", armBytes: uint32(n), layout: f[5]}
	if c.layout == "qw41" && c.mode == "Y" && len(f) == 6 {
		return c, nil
	}
	if c.layout == "sfm2" && (c.mode == "G" || c.mode == "H") && len(f) == 6 {
		return c, nil
	}
	if !((c.layout == "q4" && c.mode == "I") || (c.layout == "q4x16" && len(c.mode) == 1 && strings.Contains(saraDirectModes, c.mode)) ||
		(c.layout == "q4bits" && len(c.mode) == 1 && strings.Contains(saraScaleModes, c.mode))) || len(f) != 11 || len(f[10]) != 8 {
		return c, bad
	}
	for j, p := range []*uint32{&c.packUS, &c.verifyUS, &c.low, &c.high, &c.digest} {
		base := 10
		if j == 4 {
			base = 16
		}
		value, err := strconv.ParseUint(f[6+j], base, 32)
		if err != nil {
			return c, bad
		}
		*p = uint32(value)
	}
	if c.verifyUS == 0 || c.low == 0 || c.low > devModelLimit || c.high == 0 || c.high > 60<<20 || (c.low|c.high)%64 != 0 || c.armBytes != 0 && c.armBytes < 388<<20+c.high {
		return c, bad
	}
	return c, nil
}

func (d *device) devCapabilities(v devInfo) (devCapabilities, error) {
	if !v.caps {
		return devCapabilities{mode: "E", layout: "sfm2"}, nil
	}
	line, err := d.devSend("caps")
	if err != nil {
		return devCapabilities{}, err
	}
	return parseDevCaps(line)
}
func (c devCapabilities) print(w io.Writer) {
	arm := "unknown"
	if c.armBytes != 0 {
		arm = strconv.Itoa(int(c.armBytes >> 20))
	}
	fmt.Fprintf(w, "mode=%s gpu_checked=%t arm_mib=%s layout=%s\n", c.mode, c.checked, arm, c.layout)
	if c.layout != "sfm2" && c.layout != "qw41" {
		fmt.Fprintf(w, "pack_us=%d verify_us=%d low_bytes=%d high_bytes=%d packed_crc=%08x\n", c.packUS, c.verifyUS, c.low, c.high, c.digest)
	}
}

func devAskOptions(args []string) (string, bool, error) {
	return saraBase.askOptions(args)
}

func (s saraWindow) askOptions(args []string) (string, bool, error) {
	const usage = "usage: pillm dev ask [--kv2048 | --kv-fast | (--qwen | --qwen-tuned) [--cpu] [--trace] [--sample[=SEED] | --repeat-penalty=K [--repeat-ngram=4]]] [--ram] [--length N] [--] PROMPT"
	limit := 6
	var ram, haveLength bool
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		if args[0] == "--" {
			args = args[1:]
			break
		}
		switch {
		case args[0] == "--ram" && !ram:
			ram = true
		case args[0] == "--length" && len(args) >= 2 && !haveLength:
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 1 || n > s.maxOutput() {
				return "", false, fmt.Errorf("--length requires 1..%d tokens", s.maxOutput())
			}
			limit, haveLength, args = n, true, args[1:]
		default:
			return "", false, fmt.Errorf("%s", usage)
		}
		args = args[1:]
	}
	if len(args) != 1 {
		return "", false, fmt.Errorf("%s", usage)
	}
	frame, err := s.frame(args[0], limit)
	return frame, ram && err == nil, err
}

func (d *device) devAsk(w io.Writer, frame string) error {
	return d.devAskSession(w, frame, "")
}

func (d *device) devAskSession(w io.Writer, frame, session string) error {
	return d.devAskWindow(w, frame, session, saraBase)
}

var errKVNotRunning = errors.New("2,048トークン版が起動していません")

func (s saraWindow) checkDevice(v devInfo) error {
	if s == qwen4096 && v.window != qwen4096 {
		return errQwenNotRunning
	}
	if s != qwen4096 && v.window == qwen4096 {
		return fmt.Errorf("Qwenが起動中です。--qwen を指定してください")
	}
	if s == saraKV2048 && v.window != saraKV2048 {
		return fmt.Errorf("%w。make sarashina-dev-kv2048 の後に dev chat --kv2048 --ram を使ってください", errKVNotRunning)
	}
	return nil
}

func (d *device) devAskWindow(w io.Writer, frame, session string, window saraWindow) error {
	return d.devAskEngine(w, frame, session, window, false, false)
}

func (d *device) devAskEngine(w io.Writer, frame, session string, window saraWindow, cpu, trace bool) error {
	return d.devAskTarget(w, frame, session, window, cpu, trace, nil)
}

func (d *device) devAskTarget(w io.Writer, frame, session string, window saraWindow, cpu, trace bool, target *devImage) error {
	v, err := d.devWait(w)
	if err != nil {
		return err
	}
	if !v.valid || v.phase != "idle" {
		return fmt.Errorf("no idle model, run pillm dev status or resume the update")
	}
	if target != nil && (v.source != "ram" || v.image != target.id.crc || v.model != target.model) {
		return fmt.Errorf("queued image or model changed before question (image=%08x model=%08x)", v.image, v.model.crc)
	}
	if err := window.checkDevice(v); err != nil {
		return err
	}
	if session != "" && !v.prefix {
		return fmt.Errorf("再利用には対応版が必要です。make sarashina-dev の後に dev chat --ram --reuse を使ってください")
	}
	c, err := d.devCapabilities(v)
	if err != nil {
		return err
	}
	if target != nil && (c.mode != "Y" || c.layout != target.layout) {
		return fmt.Errorf("queued capabilities changed before question (mode=%s layout=%s)", c.mode, c.layout)
	}
	if window == qwen4096 {
		if strings.HasPrefix(frame, ":%") && !v.penalty {
			return fmt.Errorf("先読み付き反復ペナルティには make qwen-trio-penalty の後に --ram を付けてください")
		}
		if strings.HasPrefix(frame, ":$") && !v.sample {
			return fmt.Errorf("サンプリング対応版が必要です。--qwen --ram で更新してください")
		}
		if c.layout != "qw41" {
			return fmt.Errorf("unexpected Qwen layout %q", c.layout)
		}
		if cpu {
			c.mode = "F"
			c.checked = true
		}
	}
	if !c.checked {
		fmt.Fprintln(w, "GPUとCPUの計算結果を照合中")
		if window == qwen4096 {
			if err := d.qwenDiagnostic(w); err != nil {
				return err
			}
		} else if err := d.saraDiagnostic(false, io.Discard); err != nil {
			return err
		}
		if v.caps {
			checked, err := d.devCapabilities(v)
			if err != nil {
				return err
			}
			if !checked.checked || checked.mode != c.mode || checked.layout != c.layout {
				return fmt.Errorf("GPU verification could not be confirmed")
			}
		}
	}
	prefix := ":"
	if v.stream {
		prefix += "~"
	}
	if session != "" {
		prefix += "@" + session
	}
	result, err := d.saraGenerateWindow(prefix+c.mode+frame[1:], w, trace, v.window)
	if err != nil {
		return err
	}
	if result.boostError != 0 || result.flags&15 != 0 {
		fmt.Fprintf(w, "動作クロックを要確認 (boost_error=%d flags=0x%x)\n", result.boostError, result.flags)
	}
	return nil
}
