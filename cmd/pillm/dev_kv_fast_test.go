package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDevKVFastOptions(t *testing.T) {
	for _, tc := range []struct {
		flags  string
		active bool
		window saraWindow
		rest   string
	}{
		{"--length 6 --kv-fast 猫", true, saraKV2048, "--length 6 猫"},
		{"--kv-fast --kv2048 --length 256", true, saraKV2048, "--length 256"},
		{"--kv2048 --reuse", false, saraKV2048, "--reuse"},
		{"-- --kv-fast", false, saraBase, "-- --kv-fast"},
		{"--length --kv-fast", false, saraBase, "--length --kv-fast"},
		{"--kv-fast -- --kv-fast", true, saraKV2048, "-- --kv-fast"},
	} {
		rest, window, active, err := devWindow(strings.Fields(tc.flags))
		if err != nil || window != tc.window || active != tc.active || strings.Join(rest, " ") != tc.rest {
			t.Fatal(tc, rest, window, active, err)
		}
	}
	for _, a := range []string{"--kv-fast --kv-fast", "--kv2048 --kv-fast --kv2048"} {
		if _, _, _, err := devWindow(strings.Fields(a)); err == nil {
			t.Fatal(a)
		}
	}
	if _, _, err := saraBase.simBuild(true); err == nil {
		t.Fatal("wrong tokenizer")
	}
	for _, bad := range []string{"ask --kv-fast 猫", "chat --kv-fast", "chat --kv-fast --ram --delta", "ask --kv-fast --ram --length 2045 猫"} {
		if err := devTalk(strings.Fields(bad), strings.NewReader(""), io.Discard, func(func(*device) error) error {
			t.Fatal("opened hardware port on invalid command", bad)
			return nil
		}); err == nil {
			t.Fatal(bad)
		}
	}
	opts := devChatOptions{ram: true, fast: true, window: saraKV2048}
	for _, op := range []string{"plan", "run", "status"} {
		want := op
		if op != "status" {
			want += " --if-changed --sd-model " + devKVFastPiKernelPath
		}
		if got := strings.Join(opts.updateArgs(op), " "); got != want {
			t.Fatal(got)
		}
	}
}

// The emulator and the board share weights, tokenizer and cache format,
// but loading the board's vector implementation on TCG costs more time.
func TestFastKernelsUseSeparateImagesAndSharedAssets(t *testing.T) {
	t.Chdir(t.TempDir())
	model := []byte("SFM2\x64test")
	data := devTestImage(t, model).data
	for _, path := range []string{devKVKernelPath, devKVFastSimKernelPath, devKVFastPiKernelPath} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(devKVKernelPath), "model.sfm"), model, 0600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(devKVKernelPath), "..", "assets")
	for i, path := range []string{devKVFastSimKernelPath, devKVFastPiKernelPath} {
		data[len(data)-1] = byte(i + 1)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{path, abs} {
			k, err := openDevImage(p)
			if err != nil || k.assets != want {
				t.Fatal(p, k.assets, err)
			}
		}
	}
	k, modelFile, err := saraKV2048.simBuild(true)
	if err != nil {
		t.Fatal(err)
	}
	defer modelFile.Close()
	if k.data[len(k.data)-1] != 1 || k.assets != want {
		t.Fatal("unexpected simulator build")
	}
	args := (devChatOptions{window: saraKV2048, ram: true, fast: true}).updateArgs("run")
	if args[len(args)-1] != devKVFastPiKernelPath || devKVFastPiKernelPath == devKVFastSimKernelPath {
		t.Fatal(args)
	}
}

// Exercise the actual chat path without the real board, SD or model.
// No regular-window build exists here, so a wrong /reload path will fail.
func TestDevKVFastChatReusesBoardImage(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(devKVFastPiKernelPath), 0700); err != nil {
		t.Fatal(err)
	}
	b := devTestImage(t, []byte("model")).data
	binary.LittleEndian.PutUint32(b[12:], saraBytes)
	binary.LittleEndian.PutUint32(b[16:], 0x96b9bf49)
	binary.LittleEndian.PutUint32(b[20:], 0xea000000)
	copy(b[24:], "P4V2")
	if err := os.WriteFile(devKVFastPiKernelPath, b, 0600); err != nil {
		t.Fatal(err)
	}
	k, err := openDevImage(devKVFastPiKernelPath)
	if err != nil || k.assets != filepath.Join(filepath.Dir(devKVKernelPath), "..", "assets") {
		t.Fatal(err, k.assets)
	}
	reply := "Pi-LLM ready sara-dev9 ready 96b9bf49\n" +
		strings.Replace(devTestInfo, "sd 00000000", fmt.Sprintf("ram %08x", k.id.crc), 1) +
		"\nDEV caps Y 1 1c000000 q4x16 0 100 310373568 61242368 e6d9b407\n"
	var sent, out bytes.Buffer
	d := device{&sent, bufio.NewReader(strings.NewReader(strings.Repeat(reply, 4)))}
	err = devTalk(strings.Fields("chat --kv-fast --ram --keep-open --length 2044 --reuse"),
		strings.NewReader("/status\n/plan\n/reload\n/quit\n"), &out, devConnected(&d))
	if err != nil || strings.Count(out.String(), "RAM unchanged") != 2 || !strings.Contains(out.String(), "action=keep") ||
		sent.String() != strings.Repeat("!:dev info\n:dev caps\n", 4) {
		t.Fatal(err, out.String(), sent.String())
	}
}

// Optional historical builds are restored into their own directories.
// Never reuse a measurement command with a different set of cases.
func kvStudyVariant(mode string) (string, error) {
	v := os.Getenv("SARA_KV_VARIANT")
	if v == "" {
		return "bench", nil
	}
	if (mode == "check" || mode == "stages") && v == "d13" {
		return v + "/bench", nil
	}
	if mode == "dev" || mode == "smoke" {
		switch v {
		case "d7", "d8", "d9", "d10", "d11", "d12":
			return v + "/bench", nil
		}
	}
	return "", fmt.Errorf("invalid study variant %q for %q", v, mode)
}

// Only the QEMU serial stream is used. All images use the same prepacked
// model and the guest validates the prepack CRC before the experiment.
func TestDevKVFast(t *testing.T) {
	mode := os.Getenv("SARA_KV_FAST")
	if mode == "" {
		t.Skip("requires prebuilt K8V7 kernels and QEMU")
	}
	root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Hour)
	defer cancel()
	var extra []string
	if s, ok := strings.CutSuffix(mode, "-icount"); ok {
		mode = s
		extra = []string{"-icount", "shift=4,sleep=off"}
		fmt.Println("ICOUNT shift=4 virtual_ns_per_instruction=16")
	}
	const dir = "build/sarashina/k8v7-fast/"
	variant, err := kvStudyVariant(mode)
	if err != nil {
		t.Fatal(err)
	}
	path := dir + variant + "/boot/kernel.img"
	switch mode {
	case "control":
		path = devKVKernelPath
	case "candidate":
		path = devKVFastSimKernelPath
	case "pi-kernel":
		path = devKVFastPiKernelPath
	case "triple", "triple-smoke":
		path = dir + "triple/run/boot/kernel.img"
	case "pair", "pair-smoke":
		path = dir + "pair/boot/kernel.img"
	case "check", "stages":
	case "smoke", "dev": // Archived exploration kernels, see the lab note.
	default:
		t.Fatal("unexpected test name")
	}
	// Relink the same benchmark at seven other offsets to check for
	// QEMU translation blocks crossing a 1 KiB guest page boundary.
	if pad := os.Getenv("SARA_KV_PAD"); pad != "" {
		n, e := strconv.Atoi(pad)
		if variant != "bench" || mode != "check" || len(extra) != 0 || e != nil || n < 128 || n >= 1024 || n%128 != 0 {
			t.Fatal("SARA_KV_PAD requires check and a multiple of 128 in 128..896")
		}
		path = fmt.Sprintf("%slayout/%d/boot/kernel.img", dir, n)
		fmt.Printf("PADDING bytes=%d\n", n)
	}
	full := mode == "pi-kernel" || mode == "triple" || mode == "triple-smoke" || mode == "candidate" || mode == "control" || mode == "pair" || mode == "pair-smoke"
	if len(extra) != 0 && full {
		t.Fatal("full sequence expects a wall clock")
	}
	var pidFile string
	if host := os.Getenv("SARA_KV_HOST"); host != "" {
		if host != "1" || (mode != "pair" && mode != "pair-smoke") {
			t.Fatal("SARA_KV_HOST=1 only applies to paired runs")
		}
		pidFile = filepath.Join(t.TempDir(), "qemu.pid")
		extra = append(extra, "-pidfile", pidFile)
	}
	k, err := openDevImage(path)
	if err != nil {
		t.Fatal(err)
	}
	modelDir := filepath.Dir(devKVKernelPath)
	k.assets = filepath.Join(modelDir, "..", "assets")
	model, err := openDevModel(filepath.Join(modelDir, "model.sfm"), k.model)
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	g, err := startDevSim(ctx, "qemu-system-arm", k, model, true, true, os.Stdout, extra...)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	if g.info.window != saraKV2048 || g.caps.mode != "Y" || g.caps.digest != 0xe6d9b407 {
		t.Fatal(g.info, g.caps)
	}
	if full {
		var processCPU func() string
		if pidFile != "" {
			data, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid := strings.TrimSpace(string(data))
			if n, err := strconv.Atoi(pid); err != nil || n < 2 {
				t.Fatal("invalid guest pid")
			}
			processCPU = func() string {
				out, err := exec.Command("ps", "-p", pid, "-o", "time=").Output()
				if err != nil || len(strings.Fields(string(out))) != 1 {
					t.Fatalf("could not sample QEMU CPU time: %v", err)
				}
				return strings.TrimSpace(string(out))
			}
		}
		testKVFastSequence(t, g.device, mode, "F", processCPU)
		return
	}
	readKVFastBench(t, g.device, mode)
}

func readKVFastBench(t *testing.T, d *device, mode string) {
	t.Helper()
	if _, err := io.WriteString(d, ":kvfast "+mode+"\n"); err != nil {
		t.Fatal(err)
	}
	line, err := saraReadLine(d.reader)
	if err != nil || !saraBanner(line) {
		t.Fatal("bad response", line, err)
	}
	fmt.Println(line)
	want := map[string]int{"smoke": 18, "dev": 72, "check": 144, "stages": 24}[mode]
	for i := 0; i <= 36+want; i++ {
		line, err = saraReadLine(d.reader)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println(line)
		if i == 36+want {
			if line != "[done]" {
				t.Fatal("missing terminator")
			}
			break
		}
		if i < 36 && !strings.HasPrefix(line, "KVREAD ") || i >= 36 && !strings.HasPrefix(line, "KVFAST ") {
			t.Fatal("invalid probe line", line)
		}
	}
}

func testKVFastSequence(t *testing.T, d *device, mode, engine string, processCPU func() string) {
	t.Helper()
	var last []int
	session := chatSession()
	ask := func(tag, prompt string, want, limit int) prefixTrial {
		t.Helper()
		fmt.Printf("TRIAL tag=%s input=%d limit=%d\n", tag, want, limit)
		var buf bytes.Buffer
		frame := fmt.Sprintf(":~@%s%s%d %s\n", session, engine, limit, prompt)
		var start string
		if processCPU != nil {
			start = processCPU()
		}
		r, err := d.saraGenerateWindow(frame, io.MultiWriter(os.Stdout, &buf), true, saraKV2048)
		if processCPU != nil {
			fmt.Printf("PROCESS %s %s %s\n", tag, start, processCPU())
		}
		if err != nil {
			t.Fatal(tag, err)
		}
		if engine == "Y" && (r.boostError != 0 || r.flags&15 != 0) {
			t.Fatal(tag, "clock or throttle error", r.boostError, r.flags)
		}
		if len(r.inputs) != want || r.reused != commonInput(last, r.inputs) || len(r.ids) == 0 || len(r.ids) != len(r.profiles) {
			t.Fatal(tag, len(r.inputs), r.reused, len(r.ids), len(r.profiles))
		}
		var scores []string
		for _, line := range strings.Split(buf.String(), "\n") {
			if strings.HasPrefix(line, "TOKEN ") {
				scores = append(scores, strings.Join(strings.Fields(line)[2:6], " "))
			}
		}
		if len(scores) != len(r.ids) {
			t.Fatal(tag, "incomplete logits")
		}
		fmt.Printf("SUMMARY input=%d reused=%d outputs=%d wall_us=%d\n", len(r.inputs), r.reused, len(r.ids), r.wall)
		last = r.inputs
		return prefixTrial{saraResult: r, scores: scores}
	}
	if strings.HasPrefix(mode, "gate-") || mode == "input-check" || mode == "short-check" || mode == "short-live" {
		runIndependentStudy(t, d, mode, ask, func() {
			session, last = chatSession(), nil
		})
		return
	}
	if mode == "full" || mode == "full-smoke" || mode == "full-live" {
		runAttentionStudy(t, d, engine, mode, ask, func() {
			session, last = chatSession(), nil
		})
		return
	}
	if mode == "triple" || mode == "triple-smoke" {
		tripleKVSequence(t, d, ask, mode == "triple-smoke")
		return
	}
	if mode == "pair" || mode == "pair-smoke" {
		pairedKVSequence(t, d, ask, mode == "pair-smoke", engine == "F")
		return
	}
	const short = "雪は何色ですか。"
	first := ask("short", short, 8, 8)
	ask("lake", "凍った湖の上を風が吹くと、岸に積もった雪はどう動くと思いますか。", 20, 8)
	full := strings.Repeat("雪。", 1022)
	// A rejected request must not leave a reusable prefix.
	bad, err := d.saraGenerateWindow(":~@"+session+engine+"2 "+full+"\n", os.Stdout, true, saraKV2048)
	if !errors.Is(err, errSaraContext) || len(bad.inputs) != 0 || len(bad.ids) != 0 {
		t.Fatal("context limit", err)
	}
	session, last = chatSession(), nil
	for _, n := range []int{127, 511, 1023, 1535} {
		ask(fmt.Sprintf("extend%d", n), strings.Repeat("雪。", (n-3)/2), n, 5)
	}
	end := ask("limit", full, 2047, 1)
	end.same(t, ask("repeat", full, 2047, 1))
	edit := strings.Repeat("雪。", 1016) + short
	prompt := ask("edit1", edit, 2040, 8)
	prompt.same(t, ask("edit2", edit, 2040, 8))
	prompt.same(t, ask("edit3", edit, 2040, 8))
	session, last = chatSession(), nil
	first.same(t, ask("return", short, 8, 8))
}

// The paired build is a temporary copy of the fast kernel plus the
// patch recorded with the experiment. Nothing in the installed image
// accepts the route selector.
func pairedKVSequence(t *testing.T, d *device, ask func(string, string, int, int) prefixTrial, smoke, filterWall bool) {
	t.Helper()
	switchTo := func(route string) { switchKVRoute(t, d, route) }
	n, limit, pairs := 2040, 8, 6
	if smoke {
		n, limit, pairs = 8, 2, 1
	}
	switchTo("B")
	if !smoke {
		// Keep every individual request comfortably below a 32-bit
		// microsecond timer wrap. These are not timed A/B observations.
		for _, size := range []int{511, 1023, 1535} {
			ask(fmt.Sprintf("grow%d", size), strings.Repeat("雨。", (size-3)/2), size, 1)
		}
	}
	prompt := strings.Repeat("雨。", (n-8)/2) + "雨は何色ですか。"
	seed := ask("prime", prompt, n, limit)
	if len(seed.ids) < 2 {
		t.Fatal("missing continuation")
	}
	run := func(tag, route string) prefixTrial {
		switchTo(route)
		r := ask(tag+route, prompt, n, limit)
		seed.same(t, r)
		if r.reused != n-1 {
			t.Fatal("wrong reuse", r.reused)
		}
		return r
	}
	run("warm", "A")
	run("warm", "B")
	for i := 1; i <= pairs; i++ {
		order := []string{"A", "B"}
		if i%2 == 0 {
			order[0], order[1] = order[1], order[0]
		}
		for retry := 0; retry < 3; retry++ {
			valid := true
			tag := fmt.Sprintf("pair%d.%d", i, retry)
			for _, route := range order {
				r := run(tag, route)
				// A short smoke prompt is only a correctness test.
				// The Pi has its own clock. Keep USB latency out of the
				// rejection rule on hardware, but log it on both platforms.
				if filterWall && !smoke && (r.total*100 < 99*r.wall || r.total*100 > 101*r.wall) {
					valid = false
				}
			}
			if valid {
				fmt.Println("PAIRED", tag, "ok")
				break
			}
			fmt.Println("PAIRED", tag, "clock")
			if retry == 2 {
				t.Fatal("clock discrepancy")
			}
		}
	}
}

func switchKVRoute(t *testing.T, d *device, route string) {
	t.Helper()
	if _, err := fmt.Fprintf(d, ":kvroute %s\n", route); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"", "KVROUTE " + route, "[done]"} {
		line, err := saraReadLine(d.reader)
		if err != nil || (i == 0 && !saraBanner(line)) || (i != 0 && line != want) {
			t.Fatal("route acknowledgement", line, err)
		}
		if i == 1 {
			fmt.Println(line)
		}
	}
}

// The additional diagnostic kernel provides A (reference), B (scalar)
// and C (ARM1176 panels) and reuses the same prefix across all three.
func tripleKVSequence(t *testing.T, d *device, ask func(string, string, int, int) prefixTrial, smoke bool) {
	t.Helper()
	n, limit := 8, 2
	prompt := "海は何色ですか。"
	switchKVRoute(t, d, "C")
	orders := []string{"ABC"}
	if !smoke {
		n, limit = 2040, 8
		orders = []string{"ABC", "CBA", "BCA", "ACB", "CAB", "BAC"}
		raw, err := os.ReadFile("experiments/2026-12-24-sarashina-k8v7-fast/coast.txt")
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
		if len(lines) != 4 {
			t.Fatal("need four successive sections")
		}
		prompt = ""
		for i, size := range []int{511, 1023, 1535} {
			prompt += lines[i]
			ask(fmt.Sprintf("grow%d", size), prompt, size, 1)
		}
		prompt += lines[3]
	}
	seed := ask("prime", prompt, n, limit)
	if len(seed.ids) < 2 {
		t.Fatal("missing continuation")
	}
	run := func(tag, order string) {
		for _, ch := range order {
			route := string(ch)
			switchKVRoute(t, d, route)
			got := ask(tag+route, prompt, n, limit)
			seed.same(t, got)
			if got.reused != n-1 {
				t.Fatal("wrong reuse", got.reused)
			}
		}
	}
	run("warm", "ABC")
	for i, order := range orders {
		run(fmt.Sprintf("triple%d", i+1), order)
		fmt.Println("TRIPLE", i+1, order)
	}
}
