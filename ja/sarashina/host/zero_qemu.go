//go:build sarafm

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type zeroStep struct {
	id, runner    int
	score, second float32
}

type zeroResult struct {
	input []int
	steps []zeroStep
	text  string
}

func (r zeroResult) ids() []int {
	var ids []int
	for _, p := range r.steps {
		if p.id != 2 {
			ids = append(ids, p.id)
		}
	}
	return ids
}

func zeroRef(w *weights, v textModel, prompt string, limit int) zeroResult {
	r := zeroResult{input: promptIDs(v, prompt)}
	require(len(r.input)+limit <= zeroContext, "context")
	fmt.Printf("MAC INPUT %v\n", r.input)
	kv := newKV(w.architecture, zeroContext)
	var y []float32
	for pos := 0; pos < len(r.input); pos += zeroBatch {
		end := min(pos+zeroBatch, len(r.input))
		y = kv.advance(w, r.input[pos:end], end == len(r.input))
	}
	for i := range limit {
		step := zeroStep{score: float32(math.Inf(-1)), second: float32(math.Inf(-1))}
		for id, z := range y {
			require(!math.IsNaN(float64(z)) && !math.IsInf(float64(z), 0), "nonfinite Mac logits")
			if z > step.score {
				step.second, step.runner = step.score, step.id
				step.id, step.score = id, z
			} else if z > step.second {
				step.runner, step.second = id, z
			}
		}
		r.steps = append(r.steps, step)
		fmt.Printf("MAC TOKEN %d %d %08x %d %08x\n", i+1, step.id, math.Float32bits(step.score), step.runner, math.Float32bits(step.second))
		if step.id == 2 || i+1 == limit {
			break
		}
		y = kv.advance(w, []int{step.id}, true)
	}
	r.text = v.decoded(r.ids())
	fmt.Printf("MAC TEXT %s\n", r.text)
	return r
}

// QEMU only receives kernel.img, the original SFM2, and UTF-8 over the
// emulated PL011. References are computed separately, never sent to it.
type zeroVM struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Scanner
	cancel context.CancelFunc
	start  time.Time
}

func zeroStart(model string, budget time.Duration) *zeroVM {
	dir := zeroBoot
	args := []string{"-M", "raspi0", "-display", "none", "-monitor", "none", "-serial", "stdio", "-no-reboot", "-bios", dir + "/kernel.img"}
	addr, e := os.ReadFile(zeroAssets + "/model.addr")
	check(e)
	if model != "" {
		args = append(args, "-device", "loader,file="+model+",addr="+string(addr)+",force-raw=on")
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	cmd := exec.CommandContext(ctx, "qemu-system-arm", args...)
	cmd.Stderr = os.Stderr
	in, e := cmd.StdinPipe()
	check(e)
	out, e := cmd.StdoutPipe()
	check(e)
	vm := &zeroVM{cmd, in, bufio.NewScanner(out), cancel, time.Now()}
	check(cmd.Start())
	return vm
}
func (v *zeroVM) close() {
	v.cancel()
	v.in.Close()
	_ = v.cmd.Wait()
}
func (v *zeroVM) line() string {
	if !v.out.Scan() {
		check(v.out.Err())
		panic("QEMU exited early or timed out")
	}
	s := v.out.Text()
	fmt.Printf("QEMU %8.3f %s\n", time.Since(v.start).Seconds(), s)
	return s
}
func (v *zeroVM) ready() {
	require(strings.HasPrefix(v.line(), "SARA ZERO "), "no firmware banner")
	require(v.line() == "CRC 96b9bf49", "wrong guest model")
	require(v.line() == "READY", "guest not ready")
}
func (v *zeroVM) send(line string) {
	_, e := io.WriteString(v.in, line+"\n")
	check(e)
}
func zeroFloat(s string) float32 {
	x, e := strconv.ParseUint(s, 16, 32)
	check(e)
	v := math.Float32frombits(uint32(x))
	require(!math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0), "nonfinite guest score")
	return v
}

func zeroInput(line string) []int {
	fields := strings.Fields(line)
	require(len(fields) >= 5 && fields[0] == "INPUT", "invalid guest input")
	var ids []int
	for _, s := range fields[1:] {
		id := iOf(s)
		require(id >= 0 && id < 102400, "bad input ID")
		ids = append(ids, id)
	}
	return ids
}

func zeroUnescape(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		if s[0] == '\\' {
			require(len(s) >= 4 && s[1] == 'x', "invalid escape")
			n, e := strconv.ParseUint(s[2:4], 16, 8)
			check(e)
			out.WriteByte(byte(n))
			s = s[4:]
		} else {
			out.WriteByte(s[0])
			s = s[1:]
		}
	}
	return strings.ToValidUTF8(out.String(), "�")
}
func (v *zeroVM) run(prompt string, limit int) zeroResult {
	fmt.Printf("REQUEST limit=%d prompt=%q\n", limit, prompt)
	v.send(fmt.Sprintf("%d %s", limit, prompt))
	r := zeroResult{input: zeroInput(v.line())}
	used := 0
	var first, last time.Duration
	started := time.Now()
	for i := range limit {
		n := len(r.input) + i
		for used < n {
			used = min(n, used+zeroBatch)
			for l := 6; l <= 24; l += 6 {
				require(v.line() == fmt.Sprintf("LAYER %d %d", used, l), "incomplete layer pass")
			}
		}
		fields := strings.Fields(v.line())
		require(len(fields) == 6 && fields[0] == "TOKEN" && iOf(fields[1]) == i+1, "bad step")
		p := zeroStep{iOf(fields[2]), iOf(fields[4]), zeroFloat(fields[3]), zeroFloat(fields[5])}
		require(p.id >= 0 && p.id < 102400 && p.runner >= 0 && p.runner < 102400 && p.id != p.runner && p.score >= p.second, "bad top two")
		r.steps = append(r.steps, p)
		last = time.Since(started)
		if i == 0 {
			first = last
		}
		if p.id == 2 {
			break
		}
	}
	text, ok := strings.CutPrefix(v.line(), "TEXT ")
	require(ok, "missing text")
	r.text = zeroUnescape(text)
	require(v.line() == "DONE" && v.line() == "READY", "incomplete output")
	fmt.Printf("RESULT text=%q steps=%d first_s=%.3f total_s=%.3f", r.text, len(r.steps), first.Seconds(), last.Seconds())
	if len(r.steps) > 1 {
		fmt.Printf(" decode_per_token_s=%.3f", (last-first).Seconds()/float64(len(r.steps)-1))
	}
	fmt.Println()
	return r
}

func zeroCompare(ref, guest zeroResult) {
	same, total := 0, len(ref.steps)
	maxDiff := 0.
	require(slices.Equal(ref.input, guest.input), "input mismatch")
	for i := range min(total, len(guest.steps)) {
		a, b := ref.steps[i], guest.steps[i]
		if a.id == b.id {
			same++
		}
		diff := math.Abs(float64(a.score) - float64(b.score))
		maxDiff = max(maxDiff, diff)
		fmt.Printf("COMPARE step=%d mac=%d arm=%d mac_score=%.6f arm_score=%.6f abs_diff=%.6f margin_mac=%.6f margin_arm=%.6f\n", i+1, a.id, b.id, a.score, b.score, diff, a.score-a.second, b.score-b.second)
	}
	fmt.Printf("MATCH input=%d/%d generated=%d/%d arm_steps=%d text_equal=%t max_abs_top1=%.6f\n", len(guest.input), len(ref.input), same, total, len(guest.steps), ref.text == guest.text, maxDiff)
	require(same == total && len(guest.steps) == total && ref.text == guest.text, "guest/reference mismatch")
}

func zeroAsk(args []string, compare bool) {
	require(len(args) >= 2, "zero-run|zero-check limit 'prompt' ['prompt' ...]")
	n, prompts := iOf(args[0]), args[1:]
	require(n >= 1 && n <= zeroContext-4, "invalid limit")
	for _, prompt := range prompts {
		require(len(prompt) >= 1 && len(prompt) <= 4096 && utf8.ValidString(prompt) && !strings.ContainsAny(prompt, "\r\n▁"), "invalid prompt")
	}
	var refs []zeroResult
	if compare {
		zeroHash(zeroModel, zeroSHA)
		a := loadArchive(zeroModel, root, 0)
		defer a.close()
		tok := newTextModel()
		w, _ := resident(a.w)
		for _, prompt := range prompts {
			refs = append(refs, zeroRef(w, tok, prompt, n))
		}
	}
	// Long contexts require many slow ARM passes under TCG. This is a
	// watchdog for a stalled VM, not a wall-clock performance threshold.
	timeout := time.Minute * time.Duration(len(prompts)*(90+n))
	v := zeroStart(zeroBoot+"/model.sfm", timeout)
	defer v.close()
	v.ready()
	for i, prompt := range prompts {
		guest := v.run(prompt, n)
		if compare {
			zeroCompare(refs[i], guest)
		}
	}
}

func init() {
	actions["zero-check"] = func(a []string) { zeroAsk(a, true) }
	actions["zero-run"] = func(a []string) { zeroAsk(a, false) }
}
