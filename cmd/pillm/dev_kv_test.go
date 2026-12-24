package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDevKV2048Options(t *testing.T) {
	args, window, fast, err := devWindow(strings.Fields("--length 2044 --kv2048 --keep-open --ram --reuse"))
	if err != nil || fast || window != saraKV2048 {
		t.Fatal(args, window, err)
	}
	o, err := window.chatOptions(args)
	if err != nil || o.limit != 2044 || !o.keepOpen || !o.reuse || !o.ram {
		t.Fatal(o, err)
	}
	if !slices.Equal(o.updateArgs("run"), []string{"run", "--if-changed", "--sd-model", devKVKernelPath}) ||
		!slices.Equal(o.updateArgs("plan"), []string{"plan", "--if-changed", "--sd-model", devKVKernelPath}) ||
		!slices.Equal(o.updateArgs("status"), []string{"status"}) {
		t.Fatal("the long window must never send a model or select the standard image")
	}
	literal, s, fast, err := devWindow([]string{"--", "--kv2048"})
	if err != nil || fast || s != saraBase || !slices.Equal(literal, []string{"--", "--kv2048"}) {
		t.Fatal(literal, s, err)
	}
	for _, bad := range []string{
		"chat --kv2048 --kv2048", "chat --kv2048 --ram --delta", "chat --kv2048 --length 2045",
		"ask --kv2048 --length 2045 猫", "ask --length --kv2048 1 猫", "ask --length 1021 猫",
	} {
		if err := devTalk(strings.Fields(bad), strings.NewReader(""), io.Discard, func(func(*device) error) error {
			t.Fatalf("opened port on %q", bad)
			return nil
		}); err == nil {
			t.Fatal(bad)
		}
	}
	q := strings.Repeat("x", 16384)
	if frame, ram, err := window.askOptions([]string{"--ram", "--length", "2044", q}); err != nil || !ram || frame != ":2044 "+q+"\n" {
		t.Fatal("extended limits", ram, err)
	}
	if _, err := window.frame(q+"x", 1); err == nil {
		t.Fatal("overlong request")
	}
	if _, err := saraBase.frame(q[:4097], 1); err == nil {
		t.Fatal("legacy request widened")
	}
	if _, _, frame, err := window.simOptions([]string{"--length", "1", q}); err != nil || frame != ":1 "+q+"\n" {
		t.Fatal("simulator limits", err)
	}
}

func TestDevKV2048LegacyReconnect(t *testing.T) {
	for _, protocol := range []string{"sara-dev1", "sara-dev8"} {
		var sent bytes.Buffer
		reply := "Pi-LLM ready " + protocol + " ready 96b9bf49\n" + devTestInfo + "\n"
		d := device{&sent, bufio.NewReader(strings.NewReader(reply))}
		err := devTalk([]string{"ask", "--kv2048", "--length", "1300", "猫"}, strings.NewReader(""), io.Discard, devConnected(&d))
		if err == nil || !strings.Contains(err.Error(), "--kv2048") || sent.String() != "!:dev info\n" {
			t.Fatal(protocol, sent.String(), err)
		}
	}
}

func TestDevKV2048InteractiveLimits(t *testing.T) {
	var out bytes.Buffer
	var frames []string
	chat := chatInput{window: saraKV2048, limit: 1}
	input := "/length 2044\n/length 2045\n猫\n/length 1\n" + strings.Repeat("猫。", 1022) + "\n/quit\n"
	err := chat.loop(strings.NewReader(input), &out, func(frame string) error {
		frames = append(frames, frame)
		if len(frames) == 1 {
			return errSaraContext
		}
		return nil
	}, nil)
	if err != nil || len(frames) != 2 || frames[0] != ":2044 猫\n" || len(frames[1]) != 4+1022*6 ||
		!strings.Contains(out.String(), "1〜2044") || !strings.Contains(out.String(), "2,048トークンまでです。質問") {
		t.Fatal("extended chat recovery", err, out.String())
	}
}

func TestDevKV2048ReconnectRequiresExplicitReload(t *testing.T) {
	chat := chatInput{window: saraKV2048, limit: 12}
	var out bytes.Buffer
	var actions []string
	err := chat.loop(strings.NewReader("猫\n/reload\n犬\n/quit\n"), &out, func(frame string) error {
		actions = append(actions, frame)
		if len(actions) == 1 {
			return errKVNotRunning
		}
		return nil
	}, func(action string) error {
		actions = append(actions, action)
		return nil
	})
	if err != nil || !slices.Equal(actions, []string{":12 猫\n", "run", ":12 犬\n"}) || !strings.Contains(out.String(), "質問は送信していません") {
		t.Fatal(err, actions, out.String())
	}
}

func TestDevKV2048MaxResponse(t *testing.T) {
	// Synthetic worst case, including seven records per step and a single
	// very long TEXT line with every byte escaped.
	var rx, tx bytes.Buffer
	fmt.Fprintln(&rx, "pi-llm / sarashina2.2 SFM2\nINPUT 9 3018 2 8")
	const count = 2044
	for i := 1; i <= count; i++ {
		for l := 6; l <= 24; l += 6 {
			fmt.Fprintf(&rx, "LAYER %d %d\n", i+3, l)
		}
		fmt.Fprintf(&rx, "PROFILE F %d frames=265 unpack=1 embed=1 cpu=1 prep=0 wait=0 collect=0 gpu_lo=0 gpu_hi=0 overlap_lo=0 overlap_hi=0 calls=0 ahead=0 v3d=0\n", i)
		fmt.Fprintf(&rx, "TOKEN %d 666 3f800000 3 3e800000 %d\nPIECE %d 666 %s\n", i, i*100, i, strings.Repeat("0a", 24))
	}
	fmt.Fprintln(&rx, "TEXT "+strings.Repeat("\\x0a", 24*count))
	fmt.Fprintf(&rx, "STATS tokens=%d eos=0 first_us=100 decode_us=%d total_us=%d run_arm=0 end_arm=0 idle_arm=0 boost_error=0 flags=0 sd_mode=1 load_us=0\n[done]\n", count, (count-1)*100, count*100)
	d := device{&tx, bufio.NewReader(&rx)}
	frame := ":~F2044 猫\n"
	if _, err := d.saraGenerate(frame, io.Discard, false); err == nil || tx.Len() != 0 {
		t.Fatal("sent oversized legacy request")
	}
	got, err := d.saraGenerateWindow(frame, io.Discard, false, saraKV2048)
	if err != nil || tx.String() != frame || len(got.ids) != count || len(got.text) != 24*count || len(got.profiles) != count {
		t.Fatal(err, len(got.ids), len(got.text), len(got.profiles))
	}
}

func TestDevKV2048PlanSkipsWrongRopeLength(t *testing.T) {
	const size = 2048 * 80 * 4
	k := devImage{assets: t.TempDir(), model: devID{saraBytes, 0x96b9bf49}, id: devID{size + 32, 42}, data: make([]byte, size+32), layout: "sfm2", planOnly: true}
	k.data[32] = 12
	if err := os.WriteFile(filepath.Join(k.assets, "rope.bin"), k.data[32:], 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ version, n int }{{8, 0}, {9, size}} {
		var sent, out bytes.Buffer
		rx := fmt.Sprintf("Pi-LLM ready sara-dev%d ready 96b9bf49\n%s\nDEV caps H 1 1c000000 sfm2\n", tc.version, devTestInfo)
		d := device{&sent, bufio.NewReader(strings.NewReader(rx))}
		err := d.devRun(&out, k, "", false)
		if err != nil || !strings.Contains(out.String(), fmt.Sprintf("copy_estimate=%d ", tc.n)) || sent.String() != "!:dev info\n:dev caps\n" {
			t.Fatal(tc, err, out.String(), sent.String())
		}
	}
}

// Exercise the actual USB kernel and parser over PL011. No SD image or
// serial port is opened. The CPU predictor is available on both kernels.
func TestDevKV2048QEMU(t *testing.T) {
	if os.Getenv("SARA_KV2048_SIM") != "1" {
		t.Skip("requires the K8V7 dev build and QEMU")
	}
	root(t)
	bin, err := exec.LookPath("qemu-system-arm")
	if err != nil {
		t.Fatal(err)
	}
	k, model, err := saraKV2048.simPair()
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Hour)
	defer cancel()
	g, err := startDevSim(ctx, bin, k, model, true, true, os.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	if g.info.window != saraKV2048 || g.caps.mode != "Y" {
		t.Fatal("unexpected kernel", g.info, g.caps)
	}
	checkKVWindow(t, g.device, "F", os.Stdout)
}

// Different RoPE lengths must be sent literally when the receiver cannot
// reuse its own table. Both images should reuse the verified packed model.
func TestDevKV2048SwitchQEMU(t *testing.T) {
	if os.Getenv("SARA_KV2048_SWITCH") != "1" {
		t.Skip("requires QEMU and both standard and K8V7 Y images")
	}
	root(t)
	bin, err := exec.LookPath("qemu-system-arm")
	if err != nil {
		t.Fatal(err)
	}
	base, model, err := saraBase.simPair()
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	wide, err := openDevImage(devKVKernelPath)
	if err != nil {
		t.Fatal(err)
	}
	if base.model != wide.model || base.layout != "q4x16" || wide.layout != base.layout || base.id == wide.id {
		t.Fatal("expected two Y builds for the same archive")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	g, err := startDevSim(ctx, bin, base, model, true, true, os.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	want := bootAnswer(t, g)
	banks := devSimBanks{g.caps.low, g.caps.high, g.caps.digest}
	for _, step := range []struct {
		k      devImage
		window saraWindow
	}{{wide, saraKV2048}, {base, saraBase}} {
		k := step.k
		k.ifChanged, k.sdModel = true, true
		if err := g.devRun(os.Stdout, k, "", false); err != nil {
			t.Fatal(err)
		}
		if err := g.check(k, true, &banks, os.Stdout); err != nil {
			t.Fatal(err)
		}
		if g.info.window != step.window || g.caps.mode != "Y" {
			t.Fatal(g.info, g.caps)
		}
		got := bootAnswer(t, g)
		if step.window == saraBase && !slices.Equal(want, got) {
			t.Fatal("restoring the original kernel changed logits", want, got)
		}
		t.Logf("window=%d status=ok short_answer=ok", step.window.tokens())
	}
}

// Explicitly opt in to using a real Pi. Require the exact running RAM
// image and a successful GPU self-test. No firmware or model is uploaded.
func TestDevKV2048Board(t *testing.T) {
	if os.Getenv("SARA_KV2048_BOARD") != "1" {
		t.Skip("requires a running and GPU-verified K8V7 Y image")
	}
	root(t)
	k, err := openDevImage(devKVKernelPath)
	if err != nil {
		t.Fatal(err)
	}
	if k.layout != "q4x16" || k.model != (devID{saraBytes, 0x96b9bf49}) {
		t.Fatal("unexpected local kernel")
	}
	err = withPiPort("", func(rw io.ReadWriter) error {
		d := device{rw, bufio.NewReaderSize(rw, 16384)}
		ready := func() error {
			v, err := d.devWait(os.Stdout)
			if err != nil {
				return err
			}
			v.print(os.Stdout)
			if v.window != saraKV2048 || !v.prefix || v.image != k.id.crc {
				return fmt.Errorf("expected K8V7 RAM image %08x", k.id.crc)
			}
			c, err := d.devCapabilities(v)
			if err != nil {
				return err
			}
			c.print(os.Stdout)
			if !devWarmPacked(v, c, k) || c.mode != "Y" || !c.checked || c.digest != 0xe6d9b407 {
				return fmt.Errorf("expected verified Y and original model")
			}
			return nil
		}
		if err := ready(); err != nil {
			return err
		}
		checkKVWindow(t, &d, "Y", os.Stdout)
		return ready()
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkKVWindow(t *testing.T, d *device, mode string, log io.Writer) {
	t.Helper()
	session := chatSession()
	ask := func(prompt string, n int, overflow bool) saraResult {
		t.Helper()
		fmt.Fprintf(log, "TRIAL mode=%s bytes=%d limit=%d overflow=%t\n", mode, len(prompt), n, overflow)
		frame := fmt.Sprintf(":~@%s%s%d %s\n", session, mode, n, prompt)
		r, err := d.saraGenerateWindow(frame, log, true, saraKV2048)
		if overflow {
			if !errors.Is(err, errSaraContext) || len(r.inputs) != 0 || len(r.ids) != 0 {
				t.Fatal("expected early context rejection", err)
			}
		} else if err != nil {
			t.Fatal(err)
		} else if mode == "Y" && (r.boostError != 0 || r.flags&15 != 0) {
			t.Fatalf("clock error=%d flags=%x", r.boostError, r.flags)
		}
		fmt.Fprintf(log, "SUMMARY input=%d reused=%d outputs=%d wall_us=%d\n", len(r.inputs), r.reused, len(r.ids), r.wall)
		return r
	}
	const short = "日本の首都はどこですか。"
	first := ask(short, 6, false)
	if first.text != "日本の首都は東京です。" || first.reused != 0 {
		t.Fatalf("short generated %q, reused=%d", first.text, first.reused)
	}
	long := strings.Repeat("猫。", 1022)
	ask(long, 2, true)
	full := ask(long, 1, false)
	if len(full.inputs) != 2047 || len(full.ids) != 1 || full.reused != 0 {
		t.Fatal("boundary", len(full.inputs), len(full.ids), full.reused)
	}
	again := ask(long, 1, false)
	if again.reused != 2046 || !slices.Equal(full.ids, again.ids) {
		t.Fatal("long prefix reuse", full.ids, again.ids, again.reused)
	}
	if mode == "Y" {
		edited := ask(strings.Repeat("猫。", 1017)+short, 7, false)
		if len(edited.inputs) != 2041 || edited.reused != commonInput(full.inputs, edited.inputs) || edited.reused <= 1024 {
			t.Fatal("edited suffix", len(edited.inputs), edited.reused)
		}
	}
	last := ask(short, 6, false)
	if last.reused != 0 || !slices.Equal(first.ids, last.ids) || last.text != first.text {
		t.Fatal("short after long", last.text, last.reused)
	}
}
