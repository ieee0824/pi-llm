package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ieee0824/pi-llm/internal/piqueue"
)

// Keep the board study's exact comparisons separate from timing: token
// timestamps can differ while the chosen and runner-up scores must not.
type measureTrace struct {
	input, text string
	tokens      []string
	stats       saraProfile
}

func readMeasureTrace(data []byte) (measureTrace, error) {
	var t measureTrace
	var first, last uint64
	var result bool
	bad := errors.New("incomplete or invalid measurement trace")
	for line := range strings.SplitSeq(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "FAULT", "ERROR", "PREFIX":
			return t, fmt.Errorf("unexpected %s in measurement", f[0])
		case "INPUT":
			if t.input != "" || len(f) < 2 {
				return t, bad
			}
			t.input = line
		case "TOKEN":
			if len(f) != 7 || t.input == "" || t.text != "" || f[1] != strconv.Itoa(len(t.tokens)+1) {
				return t, bad
			}
			when, e := strconv.ParseUint(f[6], 10, 64)
			if e != nil || when <= last {
				return t, bad
			}
			if first == 0 {
				first = when
			}
			last = when
			t.tokens = append(t.tokens, strings.Join(f[2:6], " "))
		case "TEXT":
			if last == 0 || t.text != "" {
				return t, bad
			}
			t.text = line
		case "STATS":
			if t.text == "" || t.stats != nil {
				return t, bad
			}
			m, err := saraNumbers(f[1:])
			if err != nil {
				return t, err
			}
			for _, k := range []string{"tokens", "eos", "first_us", "decode_us", "total_us", "temp_mc", "flags", "boost_error", "run_arm", "end_arm", "idle_arm", "v3d"} {
				if _, ok := m[k]; !ok {
					return t, fmt.Errorf("missing %s", k)
				}
			}
			if m["tokens"] != uint64(len(t.tokens)) || m["first_us"] != first || m["total_us"] != last || m["decode_us"] != last-first || m["eos"] > 1 {
				return t, bad
			}
			t.stats = m
		case "RESULT":
			if result || len(f) < 5 || t.stats == nil {
				return t, bad
			}
			fields, e := saraNumbers(f[1:5])
			if e != nil {
				return t, e
			}
			for _, k := range []string{"tokens", "first_us", "decode_us", "total_us"} {
				if v, ok := fields[k]; !ok || v != t.stats[k] {
					return t, bad
				}
			}
			result = true
		}
	}
	if !result {
		return t, bad
	}
	return t, nil
}

func (t measureTrace) compare(ref measureTrace) error {
	if t.input != ref.input || len(t.tokens) != len(ref.tokens) || t.stats["eos"] != ref.stats["eos"] {
		return errors.New("reference input, output length or EOS differs")
	}
	for i := range t.tokens {
		if t.tokens[i] != ref.tokens[i] {
			return fmt.Errorf("reference token or score differs at position %d", i+1)
		}
	}
	if t.text != ref.text {
		return errors.New("reference text differs")
	}
	return nil
}

func (t measureTrace) health() error {
	m := t.stats
	if m["temp_mc"] == 0 || m["temp_mc"] >= 79000 || m["flags"] != 0 || m["boost_error"] != 0 {
		return fmt.Errorf("board fault temp_mc=%d flags=%d boost_error=%d", m["temp_mc"], m["flags"], m["boost_error"])
	}
	for k, v := range map[string]uint64{"run_arm": 1000000000, "end_arm": 1000000000, "idle_arm": 700000000, "v3d": 300000000} {
		if m[k] < v-5000 || m[k] > v+5000 {
			return fmt.Errorf("unexpected clock %s=%d", k, m[k])
		}
	}
	return nil
}

func cooldown(b piqueue.Block, temp uint64) time.Duration {
	switch {
	case b.Stage == "long":
		if temp >= 75000 {
			return 110 * time.Second
		}
		if temp >= 72000 {
			return 75 * time.Second
		}
		return 45 * time.Second
	case b.Stage == "final" || b.Metering:
		if temp >= 77000 {
			return 45 * time.Second
		}
		if temp >= 75000 {
			return 30 * time.Second
		}
		if temp >= 72000 {
			return 18 * time.Second
		}
	case temp >= 77000:
		return 30 * time.Second
	case temp >= 75000:
		return 18 * time.Second
	}
	return 0
}

func measureFrame(p piqueue.Question) (string, qwenSample, error) {
	var opt qwenSample
	f, err := qwenFrame(p.Prompt, p.Length)
	if err != nil {
		return "", opt, err
	}
	var args []string
	if p.RepeatPenalty != "" {
		args = append(args, "--repeat-penalty="+p.RepeatPenalty)
	}
	if p.RepeatNgram != 0 {
		args = append(args, "--repeat-ngram="+strconv.Itoa(p.RepeatNgram))
	}
	_, opt, err = qwen4096.sampling(args)
	return f, opt, err
}

func (t measureTrace) validateAnswer(b piqueue.Block, p piqueue.Question, opt qwenSample) error {
	m := t.stats
	if m["tokens"] > uint64(p.Length) || m["eos"] == 0 && m["tokens"] < uint64(p.Length) ||
		b.Stage != "" && (m["tokens"] < 2 || m["decode_us"] == 0) {
		return errors.New("wrong token count or generation stop")
	}
	if b.CleanOnly && m["publish_modes"] != 1 {
		return errors.New("unexpected publish mode")
	}
	if opt.penalty == 0 {
		opt.penalty, opt.ngram = 100, 1
	}
	_, hasFactor := m["repeat_x100"]
	_, hasOrder := m["repeat_n"]
	if b.Stage != "" || p.RepeatPenalty != "" || hasFactor || hasOrder {
		if m["repeat_x100"] != uint64(opt.penalty) || m["repeat_n"] != uint64(opt.ngram) {
			return errors.New("wrong repetition settings")
		}
	}
	if p.Reference != "" {
		raw, e := os.ReadFile(p.Reference)
		if e != nil {
			return e
		}
		ref, e := readMeasureTrace(raw)
		if e != nil {
			return e
		}
		return t.compare(ref)
	}
	return nil
}

func checkMeasurement(req piqueue.Request) error {
	for _, b := range req.Blocks {
		k, err := openDevImage(b.Kernel)
		if err != nil {
			return err
		}
		if k.layout != "qw41" {
			return errors.New("dev-measure requires a QW41 kernel")
		}
		// Combined single/pair launches that passed CPU-only QEMU but must
		// never run on V3D. See the 2026-12-26 board study.
		switch k.id.crc {
		case 0x2030f646, 0x4bfda0f7, 0x90aa6cd9, 0x8d283ebd, 0x5a1c08e1, 0xb2b5f6d4:
			return fmt.Errorf("obsolete combined dispatch %08x", k.id.crc)
		}
		if b.KernelSHA256 != "" && filepath.Base(b.Kernel) != b.KernelSHA256 || b.ModelSHA256 != "" && filepath.Base(b.Model) != b.ModelSHA256 {
			return fmt.Errorf("%s: frozen image or model changed", b.Name)
		}
		m, err := k.openModel(b.Model)
		if err != nil {
			return err
		}
		m.Close()
		if b.Stage != "" {
			if !slices.Contains([]string{"dev", "load", "check", "long", "final"}, b.Stage) || b.Pass < 1 || b.Pass > 4 ||
				!slices.Contains([]string{"A", "D", "AD", "DA"}, b.Order) || b.Warmup == nil ||
				b.Stage == "final" && (b.Activation != "reload" || !b.RequireResidentModel) {
				return fmt.Errorf("%s: invalid study metadata or activation", b.Name)
			}
		} else if b.Order != "" || b.Pass != 0 {
			return errors.New("order and pass require a study stage")
		}
		questions := b.Questions
		if b.Warmup != nil {
			questions = append(slices.Clone(questions), *b.Warmup)
		}
		for _, p := range questions {
			if _, _, e := measureFrame(p); e != nil {
				return fmt.Errorf("%s/%s: %w", b.Name, p.ID, e)
			}
			if p.Reference != "" {
				data, e := os.ReadFile(p.Reference)
				if e != nil {
					return e
				}
				if _, e = readMeasureTrace(data); e != nil {
					return fmt.Errorf("%s/%s reference: %w", b.Name, p.ID, e)
				}
			}
		}
	}
	return nil
}
