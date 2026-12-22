package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

const (
	model  = "build/more-prose/New-42"
	mix    = "build/recall-weight/New-42-weights.json"
	prompt = "雨の降る夜"
)

type device struct {
	start    time.Time
	files    string
	table    io.Writer
	expected string
	length   int
	run      int
	port     string
	clocks   io.Writer
}

func (d *device) usb(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if d.port != "" {
		args = append([]string{"--port", d.port}, args...)
	}
	cmd := exec.CommandContext(ctx, "./build/pillm", append([]string{"usb"}, args...)...)
	b, e := cmd.CombinedOutput()
	if err := os.WriteFile(filepath.Join(d.files, name+".log"), b, 0644); err != nil {
		return "", err
	}
	v := strings.TrimSpace(strings.ReplaceAll(string(b), "\r", ""))
	if e != nil {
		return v, fmt.Errorf("%s: %s: %w", name, v, e)
	}
	if d.clocks != nil && len(args) > 0 && args[len(args)-1] == "--qpu" {
		if e := d.recordClock(name, v); e != nil {
			return v, e
		}
	}
	return v, nil
}

func (d *device) ping() error {
	v, err := d.usb("ping", "--ping")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(v, "Pi-LLM ready prompt-v2 pixel-w2 stats-v1 len1024 qpu-v1 ram1") {
		return fmt.Errorf("expected W2, got %q", v)
	}
	return nil
}
func (d *device) reload(label string) error {
	t := time.Since(d.start).Seconds()
	v, e := d.usb(label+"-transfer", "--load-model", model, "--recall-weights", mix)
	if e != nil {
		return e
	}
	if v != "RAM model active (3997996 bytes, CRC32 d9576d94)" {
		return fmt.Errorf("wrong transfer %q", v)
	}
	end := time.Since(d.start).Seconds()
	fmt.Fprintf(os.Stderr, "transfer %.3f -> %.3fs: %s\n", t, end, v)
	_, e = d.usb(label+"-selftest", "--qpu")
	return e
}
func fields(s string) map[string]int {
	v := map[string]int{}
	for _, p := range strings.Fields(s) {
		if k, raw, ok := strings.Cut(p, "="); ok {
			n, e := strconv.Atoi(raw)
			if e == nil {
				v[k] = n
			}
		}
	}
	return v
}
func (d *device) sample(phase, backend string) error {
	args := []string{"--length", strconv.Itoa(d.length), prompt}
	if backend == "cpu" {
		args = append([]string{"--cpu"}, args...)
	}
	id := fmt.Sprintf("%02d-%s-%s", d.run, phase, backend)
	start := time.Since(d.start).Seconds()
	text, e := d.usb(id, args...)
	end := time.Since(d.start).Seconds()
	if e != nil {
		return e
	}
	lines := strings.Split(text, "\n")
	if len(lines) != 4 || lines[0] != "pi-llm / pixel-a" || lines[1] != d.expected || lines[3] != "[done]" {
		return fmt.Errorf("%s output differs: %q", id, text)
	}
	m := statsLine.FindStringSubmatch(lines[2])
	if len(m) != 3 || m[1] != strconv.Itoa(d.length) {
		return fmt.Errorf("stats: %q", lines[2])
	}
	gpu, e := d.usb(id+"-qpu", "--qpu")
	if e != nil {
		return e
	}
	q := strings.Split(gpu, "\n")
	if (len(q) != 5 && len(q) != 6) || q[0] != "pi-llm / qpu" || q[len(q)-1] != "[done]" {
		return fmt.Errorf("invalid QPU report %q", gpu)
	}
	v := fields(q[1])
	for _, k := range []string{"mask", "last_mask", "calls", "us", "error", "retries"} {
		if _, ok := v[k]; !ok {
			return fmt.Errorf("missing %s", k)
		}
	}
	fmt.Fprintf(d.table, "%d,%s,%s,%.3f,%.3f,%d,%s,%d,%d,%d,%d,%d,%d\n", d.run, phase, backend, start, end, d.length, m[2], v["mask"], v["last_mask"], v["calls"], v["us"], v["error"], v["retries"])
	d.run++
	calls, mask := (5+d.length-1)*20+d.length, 3 // 5 prompt positions, 20 gate/up calls per position and 1 head per output
	if backend == "cpu" {
		calls, mask = 0, 0
	}
	if v["mask"] != 3 || v["last_mask"] != mask || v["calls"] != calls || v["error"] != 0 || v["retries"] != 0 {
		return fmt.Errorf("unexpected QPU state %q", gpu)
	}
	return nil
}
func (d *device) pair(phase string, firstCPU bool) error {
	a, b := "cpu", "auto"
	if !firstCPU {
		a, b = b, a
	}
	if e := d.sample(phase, a); e != nil {
		return e
	}
	return d.sample(phase, b)
}
func (d *device) late() error {
	if e := d.ping(); e != nil {
		return e
	}
	if _, e := d.usb("start", "--qpu"); e != nil {
		return e
	}
	for i := range 6 {
		phase := "before"
		if i == 3 {
			if e := d.reload("late"); e != nil {
				return e
			}
		}
		if i >= 3 {
			phase = "after"
		}
		if e := d.pair(phase, i%2 == 0); e != nil {
			return e
		}
	}
	return nil
}
func runPi(mode, out string) error {
	// The benchmark never sends a different dictionary or checkpoint.
	weights, alphabet, e := prepare.PixelW2Bytes(model, mix)
	if e != nil {
		return e
	}
	if len(weights) != 3997996 || crc32.ChecksumIEEE(weights) != 0xd9576d94 || crc32.ChecksumIEEE(alphabet) != 0x1ee4711e {
		return fmt.Errorf("expected the original New-42 checkpoint and dictionary")
	}
	length := 16
	if mode == "late64" {
		length = 64
	}
	raw, e := exec.Command("./build/pillm", "pixel", "--chars", strconv.Itoa(length), "--recall-weights", mix, model, prompt).Output()
	if e != nil {
		return e
	}
	text := prompt + strings.TrimSuffix(string(raw), "\n")
	if length == 16 && text != "雨の降る夜の降りている夜の降りている。その" ||
		length == 64 && fmt.Sprintf("%x", sha256.Sum256([]byte(text+"\n"))) != rain64 {
		return fmt.Errorf("unexpected Mac reference %q", text)
	}
	if e := os.Mkdir(out, 0755); e != nil {
		return e
	}
	csv, e := os.Create(filepath.Join(out, "times.csv"))
	if e != nil {
		return e
	}
	defer csv.Close()
	d := device{start: time.Now(), length: length, expected: text, files: out, table: io.MultiWriter(os.Stdout, csv)}
	fmt.Fprintln(d.table, "run,phase,backend,start_s,end_s,tokens,us,mask,last_mask,qcalls,q_us,error,retries")
	if mode == "cold" {
		return d.cold()
	}
	if mode == "clocks" || mode == "late64" {
		return d.diagnostic(mode == "late64")
	}
	if mode == "late" {
		return d.late()
	}
	return fmt.Errorf("unknown mode")
}
