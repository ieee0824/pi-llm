package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const nucPrompts = "experiments/2026-12-26-nuc-uefi-vm/holdout.json"

type nucTimedLog struct {
	start time.Time
	file  *os.File
}

func (w nucTimedLog) Write(p []byte) (int, error) {
	if _, err := fmt.Fprintf(w.file, "%.3f ", time.Since(w.start).Seconds()); err != nil {
		return 0, err
	}
	return w.file.Write(p)
}

type nucComparison struct {
	Run, Question                 int
	Seconds                       float64
	Input, IDs, Decode, Stop      bool
	Matched, Predictions, Runners int
	MaxDelta, MaxSecond           float64
}

func (r nucComparison) ok() bool { return r.Input && r.IDs && r.Decode && r.Stop }

func nucCompare(ref, got nucAnswer) nucComparison {
	d := nucComparison{Input: slices.Equal(ref.InputIDs, got.InputIDs), Decode: ref.Text == got.Text, Stop: ref.EOS == got.EOS, Predictions: max(len(ref.Tokens), len(got.Tokens))}
	for i := 0; i < min(len(ref.Tokens), len(got.Tokens)); i++ {
		want, have := ref.Tokens[i], got.Tokens[i]
		if want.ID == have.ID {
			d.Matched++
		}
		if want.Runner == have.Runner {
			d.Runners++
		}
		d.MaxDelta = max(d.MaxDelta, math.Abs(float64(want.Logit)-float64(have.Logit)))
		d.MaxSecond = max(d.MaxSecond, math.Abs(float64(want.Second)-float64(have.Second)))
	}
	d.IDs = d.Matched == d.Predictions && d.Predictions > 0
	return d
}

func nucHash(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func nucReference(t *testing.T, dir string, limit int, questions []string) []nucAnswer {
	t.Helper()
	data, err := json.MarshalIndent(questions, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	prompts := filepath.Join(dir, "questions.json")
	if err := os.WriteFile(prompts, append(data, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "build/qwenpack", "-variant", "ref", "-length", fmt.Sprint(limit), "-prompts", prompts)
	cmd.Stderr = os.Stderr
	result, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mac.jsonl"), result, 0600); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(result))
	dec.DisallowUnknownFields()
	ref := make([]nucAnswer, len(questions))
	for i := range ref {
		if err := dec.Decode(&ref[i]); err != nil {
			t.Fatal(err)
		}
		a := ref[i]
		if a.Prompt != questions[i] || !qwen4096.validInput(a.InputIDs) || len(a.Tokens) == 0 || len(a.Tokens) > limit ||
			a.EOS != qwen4096.eos(a.Tokens[len(a.Tokens)-1].ID) || !a.EOS && len(a.Tokens) != limit {
			t.Fatal("invalid Mac reference at question", i+1)
		}
	}
	if dec.Decode(&nucAnswer{}) != io.EOF {
		t.Fatal("unexpected trailing output from qwenpack")
	}
	return ref
}

func nucEvaluate(t *testing.T, name string, questions []string, limit, boots int, recoverInput bool) {
	t.Helper()
	dir, err := os.MkdirTemp("build/nuc", name+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("results", dir)
	vm := nucVM{ram: 65536, cpus: 4, lan: true, config: "audit " + nucGuestTCP, model: nucModel}
	crc := nucGateReference(t)
	efiHash := nucHash(t, nucBootPath())
	info := fmt.Sprintf("RAM_MiB=%d cpus=%d disk=nvme config=%q limit=%d boots=%d\nEFI=%s\nmodel=%s\n", vm.ram, vm.cpus, vm.config, limit, boots, efiHash, nucHash(t, nucModel))
	if err := os.WriteFile(filepath.Join(dir, "environment.txt"), []byte(info), 0600); err != nil {
		t.Fatal(err)
	}
	ref := nucReference(t, dir, limit, questions)
	table, err := os.Create(filepath.Join(dir, "compare.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer table.Close()
	var times []float64
	var correct, matched, predictions, runners int
	var maxDelta, maxSecond float64
	for boot := 0; boot < boots; boot++ {
		if nucHash(t, nucBootPath()) != efiHash {
			t.Fatal("EFI changed between runs")
		}
		base := filepath.Join(dir, fmt.Sprintf("run-%d", boot+1))
		log, err := os.Create(base + ".log")
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(base + ".jsonl")
		if err != nil {
			log.Close()
			t.Fatal(err)
		}
		var report strings.Builder
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Minute)
		w := nucTimedLog{time.Now(), log}
		err = vm.run(ctx, io.MultiWriter(&report, w), w, func(l *nucLink) error {
			if err := l.exchange("PING", "PONG"); err != nil {
				return err
			}
			if recoverInput {
				if err := nucBadFrames(l); err != nil {
					return err
				}
			}
			for n := range questions {
				idx := (n + boot) % len(questions)
				fmt.Fprintf(w, "QUESTION %d\n", idx+1)
				start := time.Now()
				got, err := l.ask(questions[idx], limit, io.Discard)
				elapsed := time.Since(start).Seconds()
				if err != nil {
					return err
				}
				if err := json.NewEncoder(out).Encode(got); err != nil {
					return err
				}
				d := nucCompare(ref[idx], got)
				d.Run, d.Question, d.Seconds = boot+1, idx+1, elapsed
				if err := json.NewEncoder(table).Encode(d); err != nil {
					return err
				}
				t.Logf("boot %d question %d %.2fs match=%v tokens=%d/%d runners=%d", d.Run, d.Question, d.Seconds, d.ok(), d.Matched, d.Predictions, d.Runners)
				times = append(times, elapsed)
				if d.ok() {
					correct++
				}
				matched += d.Matched
				predictions += d.Predictions
				runners += d.Runners
				maxDelta, maxSecond = max(maxDelta, d.MaxDelta), max(maxSecond, d.MaxSecond)
			}
			return l.exchange("QUIT", "BYE")
		})
		cancel()
		e1, e2 := log.Close(), out.Close()
		if e1 != nil || e2 != nil {
			t.Fatalf("write failed: %v %v", e1, e2)
		}
		if err != nil {
			t.Errorf("boot %d: %v (see %s.log)", boot+1, err, base)
			continue
		}
		nucCheckLayout(t, report.String(), vm, crc)
	}
	slices.Sort(times)
	if len(times) > 0 {
		t.Logf("matched %d/%d, tokens %d/%d, runners %d/%d, max |delta| %.8g / %.8g, elapsed s %.3f [%.3f,%.3f]", correct, len(questions)*boots, matched, predictions, runners, predictions, maxDelta, maxSecond, times[len(times)/2], times[0], times[len(times)-1])
	}
	if correct != len(questions)*boots {
		t.Errorf("incomplete or inconsistent answers, see %s", dir)
	}
}

func TestNucDevelopment(t *testing.T) {
	if os.Getenv("NUC_DEV_VERIFY") != "1" {
		t.Skip("make nuc-check uses a known prompt after malformed frames")
	}
	t.Chdir("../..")
	nucEvaluate(t, "development", []string{"1+1は？ 数字だけで答えて。"}, 4, 1, true)
}

func TestNucConfirmation(t *testing.T) {
	if os.Getenv("NUC_CONFIRM") != "1" {
		t.Skip("make nuc-confirm runs the three cold boots")
	}
	t.Chdir("../..")
	data, err := os.ReadFile(nucPrompts)
	if err != nil {
		t.Fatal(err)
	}
	var questions []string
	if err := json.Unmarshal(data, &questions); err != nil || len(questions) != 3 {
		t.Fatalf("expected three holdouts: %v", err)
	}
	nucEvaluate(t, "confirmation", questions, 5, 3, false)
}

// The split experiment compares against an ordinary guest boot on separate
// data. The Mac must observe the two float bit patterns, even for signed zero.
func nucBitEqual(a, b nucAnswer) bool {
	return a.Prompt == b.Prompt && a.EOS == b.EOS && a.Text == b.Text &&
		slices.Equal(a.InputIDs, b.InputIDs) && slices.EqualFunc(a.Tokens, b.Tokens, func(x, y nucPrediction) bool {
		return x.ID == y.ID && x.Runner == y.Runner &&
			math.Float32bits(x.Logit) == math.Float32bits(y.Logit) &&
			math.Float32bits(x.Second) == math.Float32bits(y.Second)
	})
}

func TestNucSplitComparison(t *testing.T) {
	if os.Getenv("NUC_SPLIT") != "1" {
		t.Skip("make nuc-split runs the separate gate comparison")
	}
	t.Chdir("../..")
	data, err := os.ReadFile("experiments/2026-12-26-nuc-uefi-split/holdout.json")
	if err != nil {
		t.Fatal(err)
	}
	var questions []string
	if err := json.Unmarshal(data, &questions); err != nil || len(questions) != 1 {
		t.Fatalf("expected one prompt: %v", err)
	}
	dir, err := os.MkdirTemp("build/nuc", "gate-")
	if err != nil {
		t.Fatal(err)
	}
	hash := nucHash(t, nucBootPath())
	t.Log("results", dir, "EFI", hash)
	var baseline nucAnswer
	for _, mode := range []string{"normal", "Bit6", "Xor8"} {
		t.Run(mode, func(t *testing.T) {
			if nucHash(t, nucBootPath()) != hash {
				t.Fatal("different firmware")
			}
			vm := nucVM{ram: 5120, cpus: 4, lan: true, config: nucGuestTCP, model: nucModel}
			if mode != "normal" {
				vm.config = strings.ToLower(mode) + " " + vm.config
			}
			path := filepath.Join(dir, mode)
			f, err := os.Create(path + ".log")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			w := nucTimedLog{time.Now(), f}
			var report strings.Builder
			var a nucAnswer
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Minute)
			defer cancel()
			err = vm.run(ctx, io.MultiWriter(w, &report), w, func(l *nucLink) error {
				if err := l.exchange("PING", "PONG"); err != nil {
					return err
				}
				got, err := l.ask(questions[0], 3, io.Discard)
				if err != nil {
					return err
				}
				a = got
				return l.exchange("QUIT", "BYE")
			})
			if err != nil {
				t.Fatal(err)
			}
			buf, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path+".jsonl", append(buf, '\n'), 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "normal" {
				if strings.Contains(report.String(), "NUC SPLIT") {
					t.Fatal("control used worker mode")
				}
				baseline = a
				return
			}
			calls := ((len(a.InputIDs)+15)/16 + len(a.Tokens) - 1) * 24
			rows := (len(a.InputIDs) + len(a.Tokens) - 1) * 24 * 4864
			want := fmt.Sprintf("NUC SPLIT %s calls=%d rows=%d\n", mode, calls, rows)
			if !strings.Contains(report.String(), "workers=ap2\n") || !strings.Contains(report.String(), want) {
				t.Errorf("missing complete checks: %s", report.String())
			}
			if !nucBitEqual(baseline, a) {
				t.Errorf("output differs from normal guest, see %s.log", path)
			}
			t.Log(strings.TrimSpace(want))
		})
	}
}
