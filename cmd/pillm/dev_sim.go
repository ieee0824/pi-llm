package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Start the same image as a RAM handoff. By default the guest converts
// the raw SFM2. For --prepack it verifies the host's packed RAM banks.
// No emulated card, host serial port or network is needed.
func devSimEntry(crc uint32, prepack bool) []byte {
	// ARM1176 little endian, loaded by QEMU into the 0x4000 trampoline area.
	// Same register convention as copy_start in start.S and hal_dev_entry.
	words := [...]uint32{
		0xe59f000c, // ldr r0, [pc, #12]  (marker)
		0xe1e01000, // mvn r1, r0
		0xe59f2008, // ldr r2, [pc, #8]   (image CRC)
		0xe1e03002, // mvn r3, r2
		0xe3a0f902, // mov pc, #0x8000
		0x504c4431, crc,
	}
	if prepack {
		words[5] = 0x504c4432
	}
	b := make([]byte, 4*len(words))
	for i, w := range words {
		binary.LittleEndian.PutUint32(b[4*i:], w)
	}
	return b
}

func devSimFlags(args []string) ([]string, bool, error) {
	return takeDevFlag(args, "--prepack")
}

// Keep options after -- as literal prompt text, and never treat an option
// value as a flag. Used before either chat or single-prompt parsing.
func takeDevFlag(args []string, flag string) ([]string, bool, error) {
	out := make([]string, 0, len(args))
	found := false
	for len(args) > 0 {
		v := args[0]
		if v == "--" || !strings.HasPrefix(v, "--") {
			return append(out, args...), found, nil
		}
		args = args[1:]
		if v == flag {
			if found {
				return nil, false, fmt.Errorf("duplicate %s", flag)
			}
			found = true
			continue
		}
		out = append(out, v)
		if (v == "--length" || v == "--repeat-penalty" || v == "--repeat-ngram") && len(args) > 0 {
			out = append(out, args[0])
			args = args[1:]
		}
	}
	return out, found, nil
}

func devSimOptions(args []string) (limit int, reuse bool, frame string, err error) {
	return saraBase.simOptions(args)
}

func (s saraWindow) simOptions(args []string) (limit int, reuse bool, frame string, err error) {
	if o, e := s.chatOptions(args); e == nil && !o.ram && !o.keepOpen {
		return o.limit, o.reuse, "", nil
	}
	if q, ram, e := s.askOptions(args); e == nil && !ram {
		return 0, false, q, nil
	}
	return 0, false, "", fmt.Errorf("usage: pillm dev sim [--kv2048 | --kv-fast | (--qwen | --qwen-tuned) [--trace] [--sample[=SEED] | --repeat-penalty=K [--repeat-ngram=4]]] [--prepack] [--length 1..%d] [--reuse | [--] PROMPT]", s.maxOutput())
}

// Keep one emulated Pi across prompts, including code-only updates. No
// SD is attached in this mode, so changes of model or packed layout use a
// second verified RAM boot before retiring the previous guest.
type devSimGuest struct {
	*device
	info   devInfo
	caps   devCapabilities
	cancel context.CancelFunc
	close  func()
}

func devSimPair() (devImage, *os.File, error) {
	return saraBase.simPair()
}

func (s saraWindow) simPair() (devImage, *os.File, error) {
	return s.simBuild(false)
}

func (s saraWindow) simBuild(fast bool) (devImage, *os.File, error) {
	return s.simVariant(fast, false)
}

func (s saraWindow) simVariant(fast, penalty bool) (devImage, *os.File, error) {
	path, target := devKernelPath, "sarashina-dev"
	if s == saraKV2048 {
		path, target = devKVKernelPath, "sarashina-dev-kv2048"
	}
	if s == qwen4096 {
		path, target = devQwenKernelPath, "qwen-zero"
		if fast {
			path, target = devQwenTunedPath, "qwen-trio-tuned"
		} else if penalty {
			path, target = devQwenPenaltyPath, "qwen-trio-penalty"
		}
	}
	modelDir := filepath.Dir(path)
	if fast && s != qwen4096 {
		if s != saraKV2048 {
			return devImage{}, nil, fmt.Errorf("K8V7 requires the 2048-token window")
		}
		path, target = devKVFastSimKernelPath, "sarashina-dev-kv-fast-sim"
	}
	k, err := openDevImage(path)
	if err != nil {
		return k, nil, fmt.Errorf("make %s でビルドしてください: %w", target, err)
	}
	model, err := k.openModel(filepath.Join(modelDir, "model.sfm"))
	return k, model, err
}

func (g *devSimGuest) check(k devImage, reuse bool, banks *devSimBanks, w io.Writer) error {
	v, err := g.devWait(io.Discard)
	if err != nil {
		return err
	}
	if !v.valid || v.phase != "idle" || v.source != "ram" || v.image != k.id.crc || v.model != k.model {
		return fmt.Errorf("unexpected QEMU image or model")
	}
	if reuse && !v.prefix {
		return fmt.Errorf("このビルドは --reuse に未対応です")
	}
	c, err := g.devCapabilities(v)
	if err != nil {
		return err
	}
	if c.layout != k.layout && c.layout != "sfm2" {
		return fmt.Errorf("unexpected QEMU model layout")
	}
	if banks != nil && (c.layout != k.layout || c.packUS != 0 || c.verifyUS == 0 ||
		(devSimBanks{c.low, c.high, c.digest}) != *banks) {
		return fmt.Errorf("simulator did not verify the host-packed model")
	}
	g.info, g.caps = v, c
	fmt.Fprintf(w, "QEMU ready  image=%08x model=%08x layout=%s\n", v.image, v.model.crc, c.layout)
	return nil
}

type devSimBanks struct{ low, high, crc uint32 }

// Snapshot a single matching kernel/model pair. The firmware's packed CRC
// covers the working spans; the source CRC also covers the original header
// and any bytes that will cease to be model data after transformation.
func devSimBootFiles(ctx context.Context, dir string, k devImage, model *os.File, prepack bool) (devSimBanks, error) {
	var result devSimBanks
	if prepack && !k.packed {
		return result, fmt.Errorf("--prepack requires a packed RAM kernel")
	}
	// All arguments below are fixed basenames. QEMU's comma-separated
	// device options must not be constructed from arbitrary user paths.
	if err := os.WriteFile(filepath.Join(dir, "kernel.img"), k.data, 0600); err != nil {
		return result, err
	}
	if err := os.WriteFile(filepath.Join(dir, "entry.bin"), devSimEntry(k.id.crc, prepack), 0600); err != nil {
		return result, err
	}
	dst, err := os.OpenFile(filepath.Join(dir, "model.sfm"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return result, err
	}
	sum := crc32.NewIEEE()
	_, err = io.CopyN(io.MultiWriter(dst, sum), io.NewSectionReader(model, 0, int64(k.model.size)), int64(k.model.size))
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return result, err
	}
	if sum.Sum32() != k.model.crc {
		return result, fmt.Errorf("model changed during simulator snapshot")
	}
	if !prepack {
		return result, nil
	}

	// Reuse the same pinned Go build helper as make sarashina-dev. Only
	// fixed argument names and a private directory reach the helper.
	cmd := exec.CommandContext(ctx, "build/sarashina/zero/mix", "sim-pack", dir, k.layout)
	data, err := cmd.CombinedOutput()
	if err != nil {
		if detail := strings.TrimSpace(string(data)); detail != "" {
			return result, fmt.Errorf("sim-pack (make sarashina-dev): %w: %.512s", err, detail)
		}
		return result, fmt.Errorf("sim-pack (make sarashina-dev): %w", err)
	}
	if _, err = fmt.Sscanf(string(data), "SIM %d %d %x", &result.low, &result.high, &result.crc); err != nil ||
		result.low < k.model.size || result.low > devModelLimit || result.high == 0 || result.high > 60<<20 || (result.low|result.high)%64 != 0 {
		return result, fmt.Errorf("invalid simulator bank sizes")
	}
	for file, n := range map[string]uint32{"bank-low.bin": result.low, "bank-high.bin": result.high} {
		info, e := os.Lstat(filepath.Join(dir, file))
		if e != nil || !info.Mode().IsRegular() || info.Size() != int64(n) {
			return result, fmt.Errorf("invalid %s for simulator", file)
		}
	}
	return result, nil
}

func devSimCommand(ctx context.Context, bin, dir string, prepack bool) *exec.Cmd {
	args := []string{"-M", "raspi0", "-display", "none", "-monitor", "none", "-serial", "stdio", "-nic", "none",
		"-device", "loader,file=kernel.img,addr=0x8000,force-raw=on"}
	if prepack {
		// Low 80..376 MiB and high 384..444 MiB. The entire 8 MiB
		// kernel staging area between the two banks remains untouched.
		args = append(args, "-device", "loader,file=bank-low.bin,addr=0x05000000,force-raw=on",
			"-device", "loader,file=bank-high.bin,addr=0x18000000,force-raw=on")
	} else {
		args = append(args, "-device", "loader,file=model.sfm,addr=0x05000000,force-raw=on")
	}
	args = append(args, "-device", "loader,file=entry.bin,addr=0x4000,force-raw=on,cpu-num=0")
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.Stderr = dir, os.Stderr
	return cmd
}

func startDevSim(parent context.Context, bin string, k devImage, model *os.File, reuse, prepack bool, w io.Writer, extraArgs ...string) (*devSimGuest, error) {
	ctx, cancel := context.WithCancel(parent)
	started := false
	defer func() {
		if !started {
			cancel()
		}
	}()
	dir, err := os.MkdirTemp("", "pillm-sim-")
	if err != nil {
		return nil, err
	}
	defer func() {
		if dir != "" {
			os.RemoveAll(dir)
		}
	}()
	timer := time.AfterFunc(6*time.Minute, cancel)
	defer timer.Stop()
	fmt.Fprintln(w, "QEMUでRAM起動と重みを検査中。CPUのみで実行します。推論時間はシミュレータの値です。")
	banks, err := devSimBootFiles(ctx, dir, k, model, prepack)
	if err != nil {
		return nil, err
	}
	cmd := devSimCommand(ctx, bin, dir, prepack)
	cmd.Args = append(cmd.Args, extraArgs...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		if r, ok := cmd.Stdin.(io.Closer); ok {
			_ = r.Close()
		}
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	closeGuest := func() { cancel(); _ = in.Close(); _ = cmd.Wait() }
	defer func() {
		if !started {
			closeGuest()
		}
	}()
	d := device{struct {
		io.Reader
		io.Writer
	}{out, in}, bufio.NewReaderSize(out, 16384)}
	line, err := saraReadLine(d.reader)
	if err != nil {
		return nil, fmt.Errorf("QEMU boot: %w", err)
	}
	if !strings.HasPrefix(line, fmt.Sprintf("SARA MODEL ready crc=%08x load_us=", k.model.crc)) {
		return nil, fmt.Errorf("unexpected QEMU boot reply %q", line)
	}
	g := &devSimGuest{device: &d, cancel: cancel, close: closeGuest}
	var expected *devSimBanks
	if prepack {
		expected = &banks
	}
	if err := g.check(k, reuse, expected, w); err != nil {
		return nil, err
	}
	if prepack {
		fmt.Fprintf(w, "Macで配置済み  ARMで照合完了  crc=%08x\n", banks.crc)
	}
	// The guest loader has consumed its snapshot. Keep neither an extra
	// archive nor the host file descriptor while waiting for a prompt.
	if err = os.RemoveAll(dir); err != nil {
		return nil, err
	}
	dir = ""
	started = true
	return g, nil
}

// Own both the running QEMU and any replacement from the first snapshot
// until the final Wait, including time spent idle at the prompt.
func devSim(args []string, input io.Reader, w io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := devSimSession(ctx, args, input, w)
	if ctx.Err() != nil {
		return fmt.Errorf("QEMUの処理を中断しました")
	}
	return err
}

// Only used by the foreground CLI. A terminal read can block indefinitely
// and not all terminals support SetReadDeadline. Keep that read off the
// path that must reap the guest on Ctrl+C. On cancellation the CLI exits
// even if the outstanding stdin read has not returned. Never read ahead.
type simTerminal struct{ ctx context.Context }

func (r simTerminal) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	buf := make([]byte, len(dst))
	go func() {
		n, err := os.Stdin.Read(buf)
		done <- result{n, err}
	}()
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case v := <-done:
		return copy(dst, buf[:v.n]), v.err
	}
}

func devSimSession(ctx context.Context, args []string, input io.Reader, w io.Writer) error {
	args, prepack, err := devSimFlags(args)
	if err != nil {
		return err
	}
	args, window, fast, err := devWindow(args)
	if err != nil {
		return err
	}
	args, _, trace, err := window.qwenFlags(args)
	if err != nil {
		return err
	}
	args, sample, err := window.sampling(args)
	if err != nil {
		return err
	}
	limit, reuse, frame, err := window.simOptions(args)
	if err != nil {
		return err
	}
	bin, err := exec.LookPath("qemu-system-arm")
	if err != nil {
		return fmt.Errorf("qemu-system-arm が必要です: %w", err)
	}
	started := time.Now()
	k, model, err := window.simVariant(fast, sample.penalty != 0)
	if err != nil {
		return err
	}
	g, err := startDevSim(ctx, bin, k, model, reuse, prepack, w)
	model.Close()
	if err != nil {
		return err
	}
	defer func() { g.close() }()
	fmt.Fprintf(w, "入力受付まで %.3f 秒（Mac上の実時間）\n", time.Since(started).Seconds())
	session := ""
	if reuse {
		session = "@" + chatSession()
	}
	ask := func(q string) error {
		if err := window.checkDevice(g.info); err != nil {
			return err
		}
		prefix := ":"
		if g.info.stream {
			prefix += "~"
		}
		q = sample.apply(q, w)
		_, e := g.saraGenerateWindow(prefix+session+"F"+q[1:], w, trace, g.info.window)
		return e
	}
	if frame != "" {
		return ask(frame)
	}
	update := func(action string) error {
		if action == "status" {
			return devUpdateCommand(devConnected(g.device), []string{"status"}, w)
		}
		updating := time.Now()
		next, m, e := window.simVariant(fast, sample.penalty != 0)
		if e != nil {
			fmt.Fprintf(w, "ビルドを確認できないため、現在のQEMUを使い続けます。%v\n", e)
			return nil
		}
		defer m.Close()
		if g.info.model != next.model || g.caps.layout != next.layout {
			if action == "plan" {
				fmt.Fprintf(w, "plan only action=restart-qemu image=%08x model=%08x layout=%s\n", next.id.crc, next.model.crc, next.layout)
				return nil
			}
			fmt.Fprintln(w, "重みか配置が変わったため、新しいQEMUで検査してから切り替えます。")
			replacement, err := startDevSim(ctx, bin, next, m, reuse, prepack, w)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				fmt.Fprintf(w, "起動に失敗したため、元のQEMUで続けます。%v\n", err)
				return nil
			}
			g.close()
			g = replacement
			fmt.Fprintf(w, "モデルの切り替えに %.3f 秒（Mac上の実時間）\n", time.Since(updating).Seconds())
			return nil
		}
		// simPair has already read and verified the complete local
		// archive. In this branch the guest has the same verified model.
		next.ifChanged, next.planOnly = true, action == "plan"
		timer := time.AfterFunc(6*time.Minute, g.cancel)
		defer timer.Stop()
		if err := g.devRun(w, next, "", false); err != nil {
			return err
		}
		if next.planOnly || g.info.image == next.id.crc {
			return nil
		}
		return g.check(next, reuse, nil, w)
	}
	if f, ok := input.(*os.File); ok && f == os.Stdin {
		input = simTerminal{ctx}
	}
	chat := chatInput{limit: limit, window: window}
	return chat.loop(input, w, ask, update)
}
