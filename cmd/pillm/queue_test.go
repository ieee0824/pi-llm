package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ieee0824/pi-llm/internal/piqueue"
)

type testProgress struct{ steps []string }

func (p *testProgress) Step(name string) error { p.steps = append(p.steps, name); return nil }
func (p *testProgress) Mark(name string) error { return p.Step(name) }

const queueReady = "Pi-LLM ready qwen-dev3 ready be34a60c\nDEV info ram 4ef3c76c 126b2640 be34a60c 1 idle 00000000 00000000 00000000 00000000\nDEV caps Y 1 1c000000 qw41\n"
const queueResponse = qwenBanner + "\nINPUT 151644 8948 198 2610 525 1207 16948 11 3465 553 54364 14817 13 1446 525 264 10950 17847 13 151645 198 151644 872 198 16 151645 198 151644 77091 198\nLAYER 16 6\nLAYER 16 12\nLAYER 16 18\nLAYER 16 24\nLAYER 30 6\nLAYER 30 12\nLAYER 30 18\nLAYER 30 24\nTOKEN 1 151645 416d8d26 10 414e997a 123\nPIECE 1 151645 -\nTEXT \nSTATS tokens=1 eos=1 first_us=123 decode_us=0 total_us=123 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=0 load_us=7 v3d=300000000 temp_mc=65000 repeat_x100=100 repeat_n=1\n[done]\n"

func fixtureMeasurement(t *testing.T, d *device) measurement {
	t.Helper()
	return measurement{d: d, run: &testProgress{}, dir: filepath.Join(t.TempDir(), "block"),
		k: devImage{layout: "qw41", id: devID{128, 0x4ef3c76c}, model: devID{309012032, 0xbe34a60c}},
		b: piqueue.Block{Name: "case", Activation: "require", Questions: []piqueue.Question{{ID: "ask", Prompt: "1", Length: 6}}}}
}

func TestQueueMeasurement(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok, block  bool
		sent       int
	}{
		{"success", strings.Repeat(queueReady, 5) + queueResponse + queueReady, true, false, 1},
		{"ifChanged", strings.Repeat(queueReady, 6) + queueResponse + queueReady, true, false, 1},
		{"ready mismatch", strings.Replace(queueReady, "4ef3c76c", "4ef3c76d", 1), false, false, 0},
		{"pending", strings.Replace(queueReady, " idle ", " error ", 1), false, true, 0},
		{"changed before ask", strings.Repeat(queueReady, 4) + strings.Replace(queueReady, "4ef3c76c", "4ef3c76d", 1), false, true, 0},
		{"capabilities changed", strings.Repeat(queueReady, 4) + strings.Replace(queueReady, "caps Y", "caps F", 1), false, true, 0},
		{"lost answer", strings.Repeat(queueReady, 5) + qwenBanner + "\n", false, true, 1},
		{"hot", strings.Repeat(queueReady, 5) + strings.Replace(queueResponse, "65000", "79000", 1), false, true, 1},
		{"power", strings.Repeat(queueReady, 5) + strings.Replace(queueResponse, "flags=0", "flags=16", 1), false, true, 1},
		{"clock", strings.Repeat(queueReady, 5) + strings.Replace(queueResponse, "300000000", "250000000", 1), false, true, 1},
		{"lost final status", strings.Repeat(queueReady, 5) + queueResponse, false, true, 1},
		{"reference mismatch", strings.Repeat(queueReady, 5) + queueResponse + queueReady, false, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w bytes.Buffer
			d := &device{&w, bufio.NewReader(strings.NewReader(tc.body))}
			m := fixtureMeasurement(t, d)
			if tc.name == "ifChanged" {
				m.b.Activation = "if-changed"
			}
			if tc.name == "reference mismatch" {
				data := strings.Replace(queueResponse, "416d8d26", "416d8d27", 1) + "RESULT tokens=1 first_us=123 decode_us=0 total_us=123\n"
				ref := filepath.Join(t.TempDir(), "ref")
				if err := os.WriteFile(ref, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
				m.b.Questions[0].Reference = ref
				m.b.Questions = append(m.b.Questions, piqueue.Question{ID: "next", Prompt: "2", Length: 6})
			}
			err := m.execute()
			if (err == nil) != tc.ok || piqueue.MustStop(err) != tc.block || strings.Count(w.String(), ":~Y") != tc.sent || strings.Contains(w.String(), ":dev begin") {
				t.Fatalf("err=%v sent=%q", err, w.String())
			}
			if tc.name == "reference mismatch" && !strings.Contains(err.Error(), "case/ask") {
				t.Fatal("missing failing question", err)
			}
			if tc.ok {
				for _, name := range []string{"boot.log", "plan.log", "order.txt", "ask.log", "before.txt", "after.txt", "image.txt", "source.txt", "current.txt"} {
					if f, e := os.Stat(filepath.Join(m.dir, name)); e != nil || f.Size() == 0 {
						t.Fatal(name, e)
					}
				}
			}
		})
	}
}

func TestQueueStudyChecks(t *testing.T) {
	sample, err := os.ReadFile("../../experiments/2026-12-25-qwen-trio-penalty/device/dev/1-D.log")
	if err != nil {
		t.Fatal(err)
	}
	trace, err := readMeasureTrace(sample)
	if err != nil || trace.health() != nil {
		t.Fatal(err, trace.health())
	}
	if err = trace.validateAnswer(piqueue.Block{Stage: "dev"}, piqueue.Question{Length: 256}, qwenSample{penalty: 120, ngram: 4}); err != nil {
		t.Fatal(err)
	}
	if trace.validateAnswer(piqueue.Block{Stage: "dev"}, piqueue.Question{Length: 256}, qwenSample{}) == nil {
		t.Fatal("accepted changed settings")
	}
	for _, invalid := range []string{"PREFIX 24\n", "ERROR failed\n", "FAULT timeout\n", "RESULT\n", "STATS\n"} {
		if _, e := readMeasureTrace(append(bytes.Clone(sample), invalid...)); e == nil {
			t.Fatal("accepted", invalid)
		}
	}
	for _, tc := range []struct {
		stage   string
		meter   bool
		temp    uint64
		seconds int
	}{
		{"dev", false, 74999, 0}, {"dev", false, 75000, 18}, {"dev", false, 77000, 30},
		{"dev", true, 72000, 18}, {"final", false, 75000, 30}, {"final", false, 77000, 45},
		{"long", false, 71000, 45}, {"long", true, 72000, 75}, {"long", true, 75000, 110},
	} {
		if cooldown(piqueue.Block{Stage: tc.stage, Metering: tc.meter}, tc.temp) != time.Duration(tc.seconds)*time.Second {
			t.Fatal(tc)
		}
	}
}

func TestQueueCLIWaitAndExclusion(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("needs flock")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	q, e := piqueue.Default()
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(home, "fixture")
	if e = os.WriteFile(file, []byte("q"), 0600); e != nil {
		t.Fatal(e)
	}
	req := piqueue.Request{Version: 1, Kind: "dev-measure", Name: "one", RunTimeout: "2m", Blocks: []piqueue.Block{
		{Name: "b", Activation: "require", Kernel: file, Model: file, Questions: []piqueue.Question{{ID: "a", Prompt: "h", Length: 3}}}}}
	for range 2 {
		if _, e = q.Submit("", req, func(piqueue.Request) error { return nil }); e != nil {
			t.Fatal(e)
		}
	}
	call := func(want int, args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		err := runQueue(q, args, nil, &buf, io.Discard)
		var exit queueExit
		if want == 0 && err != nil || want != 0 && (!errors.As(err, &exit) || exit.code != want) {
			t.Fatalf("%v: want exit %d, got %v", args, want, err)
		}
		return buf.String()
	}
	call(75, "wait", "1")
	var v queueView
	if e = json.Unmarshal([]byte(call(0, "show", "2", "--json")), &v); e != nil || v.Ahead != 1 {
		t.Fatal(e, v)
	}
	call(0, "cancel", "2")
	call(3, "wait", "2")
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	go func() {
		done <- q.Work(ctx, false, piqueue.Worker{Execute: func(r *piqueue.Run, _ piqueue.Request) error {
			close(started)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}})
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	call(124, "wait", "1", "--timeout", "5ms")
	if !strings.Contains(call(0, "list"), "running") || !strings.Contains(call(0, "logs", "1"), "verify") {
		t.Fatal("no progress")
	}
	for _, args := range [][]string{{"dev", "--port", "/not/a/device", "status"}, {"usb", "--port", "/not/a/device", "--ping"}, {"dev", "status"}} {
		if err := run(args); !errors.Is(err, piqueue.ErrBusy) {
			t.Fatal(args, err)
		}
	}
	call(0, "pause")
	close(release)
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if got := call(0, "wait", "1"); got != q.Dir(1)+"\n" {
			t.Fatal(got)
		}
	}
}
