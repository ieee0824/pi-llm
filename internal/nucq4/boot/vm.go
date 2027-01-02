package boot

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const profile = "ram tcp 10.0.2.15 10.0.2.100 24041\n"

func runVM(ctx context.Context, root string, args []string, out io.Writer) error {
	if len(args) < 3 {
		return errors.New("expected EFI SHA256 NEW_DIR [--old OLD_EFI] [--only qemu|bochs] [--bochs DIR] [--resume]")
	}
	efi, sha := args[0], args[1]
	dir, err := filepath.Abs(args[2])
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("boot vm", flag.ContinueOnError)
	old := flags.String("old", filepath.Join(root, "build/nuc/qwen-moe/smp/index-reuse1/esp", bootFile), "previous indexed EFI")
	only := flags.String("only", "both", "both, qemu, bochs")
	bx := flags.String("bochs", filepath.Join(root, "build/nuc/25/bochs"), "Bochs folder")
	resume := flags.Bool("resume", false, "also test interrupted upload with the first model page and the ephemeral loader")
	if err = flags.Parse(args[3:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || (*only != "both" && *only != "qemu" && *only != "bochs") || *resume && *only == "bochs" {
		return errors.New("invalid VM arguments")
	}
	blob, err := candidate(root, efi, sha)
	if err != nil {
		return err
	}
	if err = q4.NewDir(dir); err != nil {
		return err
	}
	if *only != "bochs" {
		previous, err := application(*old, predecessor)
		if err != nil {
			return fmt.Errorf("predecessor: %w", err)
		}
		key, stage, err := buildLoader(ctx, root, dir, out)
		if err != nil {
			return err
		}
		defer clear(key)
		log, err := newLog(filepath.Join(dir, "switch.log"))
		if err != nil {
			return err
		}
		defer log.Close()
		if err = qemu(ctx, stage, key, filepath.Join(dir, "switch.console"), true, func(ctx context.Context, l *links) error {
			if err := l.load(ctx, key, previous); err != nil {
				return fmt.Errorf("load predecessor: %w", err)
			}
			fmt.Fprintln(log, "Origin", predecessor)
			if err := l.handoff(ctx, key, blob, log); err != nil {
				return err
			}
			return l.checkTCP(ctx, key, log)
		}); err != nil {
			return err
		}
		if err = unchanged(efi, sha); err != nil {
			return err
		}
		if _, err = fmt.Fprintln(io.MultiWriter(log, out), "Q4_SWITCH_VM_OK", sha); err != nil {
			return err
		}
		if *resume {
			if err = resumeVM(ctx, root, stage, key, efi, sha, filepath.Join(dir, "resume.console"), filepath.Join(dir, "resume.log"), out); err != nil {
				return err
			}
		}
	}
	if *only != "qemu" {
		for _, cpu := range []string{"tigerlake", "corei7_skylake_x"} {
			if err = bochs(ctx, *bx, filepath.Join(dir, cpu), cpu, blob, out); err != nil {
				return fmt.Errorf("%s: %w", cpu, err)
			}
		}
	}
	if err = unchanged(efi, sha); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Q4_DOT_VM_OK", *only, sha)
	return err
}

func unchanged(path, sha string) error {
	got, err := q4.FileDigest(path)
	if err != nil {
		return err
	}
	if sha != got {
		return fmt.Errorf("file changed during check: %s", path)
	}
	return nil
}
func buildLoader(ctx context.Context, root, dir string, out io.Writer) (ed25519.PrivateKey, string, error) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", err
	}
	// Only generated relative paths are passed to make. No private key is
	// persisted. A new build directory for staging avoids stale public keys.
	base, err := os.MkdirTemp(filepath.Join(root, "build/nuc"), "loader-stage-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(base)
	rel := filepath.Join("build/nuc", filepath.Base(base))
	if err = q4.WriteNew(filepath.Join(base, "public"), public); err != nil {
		return nil, "", err
	}
	m := exec.CommandContext(ctx, "make", "-j1", "nuc-lanboot", "NUC_LANBOOT_PUBLIC=$(abspath "+rel+"/public)",
		"NUC_LANBOOT_DIR=build/nuc/qwen-moe/smp/go-vm-loader", "NUC_LANBOOT_ESP="+rel+"/stage")
	m.Dir = root
	m.Env = append(os.Environ(), "CARGO_NET_OFFLINE=true")
	m.Stdout, m.Stderr = out, out
	if err = m.Run(); err != nil {
		return nil, "", fmt.Errorf("build temporary launcher: %w", err)
	}
	stage := filepath.Join(dir, "stage")
	if err = os.MkdirAll(filepath.Join(stage, "EFI/BOOT"), 0700); err != nil {
		return nil, "", err
	}
	for _, name := range []string{"public", "stage/nuc.cfg", "stage/" + bootFile} {
		data, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			return nil, "", err
		}
		if err = q4.WriteNew(filepath.Join(dir, name), data); err != nil {
			return nil, "", err
		}
	}
	return key, stage, nil
}

// Run one foreground emulator at a time. Stop the guest and its netcat
// children on all exits, and unblock the protocol loop if the emulator dies.
func emulate(ctx context.Context, cmd *exec.Cmd, console string, exercise func(context.Context) error) error {
	f, err := newLog(console)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd.Stdout, cmd.Stderr = f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = cmd.Start(); err != nil {
		return err
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); cancel() }()
	err = exercise(child)
	if child.Err() != nil && ctx.Err() == nil {
		err = fmt.Errorf("emulator stopped, see %s: %w", console, errors.Join(err, child.Err()))
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
	}
	return err
}
func envPath(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
func qemu(ctx context.Context, stage string, key ed25519.PrivateKey, console string, smt bool, run func(context.Context, *links) error) error {
	exe, err := exec.LookPath("qemu-system-x86_64")
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	nc, err := exec.LookPath("nc")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(nc) || strings.ContainsAny(nc, ", \r\n\t") {
		return errors.New("expected an absolute netcat path")
	}
	stage, err = filepath.Abs(stage)
	if err != nil {
		return err
	}
	cfg, err := os.ReadFile(filepath.Join(stage, "nuc.cfg"))
	if err != nil {
		return err
	}
	loaderPath := filepath.Join(stage, bootFile)
	image, err := os.ReadFile(loaderPath)
	if err != nil {
		return err
	}
	if string(cfg) != profile || !bytes.Contains(image, key.Public().(ed25519.PublicKey)) {
		return errors.New("wrong VM profile or launcher key")
	}
	rom := envPath("NUC_QEMU_DATA", filepath.Join(filepath.Dir(exe), "../share/qemu"))
	code := envPath("NUC_OVMF_CODE", filepath.Join(rom, "edk2-x86_64-code.fd"))
	template, err := os.ReadFile(envPath("NUC_OVMF_VARS", filepath.Join(rom, "edk2-i386-vars.fd")))
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "q4-vars-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	nv := filepath.Join(tmp, "vars.fd")
	if err = q4.WriteNew(nv, template); err != nil {
		return err
	}
	if strings.ContainsAny(stage+code+nv, ",\r\n") {
		return errors.New("cannot use comma or newline in QEMU drive path")
	}
	l, err := listen(true)
	if err != nil {
		return err
	}
	defer l.close()
	lan := "user,id=lan,restrict=on"
	for i, port := range []int{q4.Port + 1, q4.Port} {
		lan += fmt.Sprintf(",guestfwd=tcp:%s:%d-cmd:%s 127.0.0.1 %d", q4.Host, port, nc, l.port(i))
	}
	cpu, smp, mem := "max", "1", "1024"
	if smt {
		cpu, smp, mem = "max,vendor=GenuineIntel", "4,sockets=1,cores=2,threads=2", "2560"
	}
	cmd := exec.Command(exe, "-no-reboot", "-nodefaults", "-machine", "q35", "-accel", "tcg,thread=single", "-cpu", cpu,
		"-smp", smp, "-m", mem, "-monitor", "none", "-serial", "stdio", "-display", "none", "-vga", "none",
		"-drive", "if=pflash,format=raw,unit=0,readonly=on,file="+code,
		"-drive", "if=pflash,format=raw,unit=1,file="+nv,
		"-drive", "if=none,id=esp,file=fat:"+stage+",format=raw,readonly=on",
		"-device", "qemu-xhci,id=xhci", "-device", "usb-storage,bus=xhci.0,drive=esp,bootindex=1",
		"-netdev", lan, "-device", "virtio-net-pci,romfile=,netdev=lan,bootindex=2")
	if err = emulate(ctx, cmd, console, func(child context.Context) error { return run(child, l) }); err != nil {
		return err
	}
	return unchanged(loaderPath, q4.Digest(image))
}
func (l *links) checkTCP(ctx context.Context, key ed25519.PrivateKey, log io.Writer) error {
	q, err := l.connect(ctx, app)
	if err != nil {
		return err
	}
	defer q.Close()
	h, err := q.Hello(true, true)
	if err != nil {
		return err
	}
	if h.Pages != 0 || h.Wide != 0 {
		return errors.New("expected empty TCG guest")
	}
	// Leave the raw synthetic 32K prompts out of the log.
	p := probe{ask: q.Ask, state: h.State}
	if err = p.tcp(); err != nil {
		return err
	}
	q.Close()
	fmt.Fprintln(log, "Q4 TCP protocol, 32768 positions, session and draft OK")
	again, err := l.connect(ctx, app)
	if err != nil {
		return err
	}
	defer again.Close()
	again.Log = log
	h2, err := again.Hello(true, true)
	if err != nil {
		return err
	}
	if h2 != h {
		return errors.New("different CPU state after reconnect")
	}
	if err = again.Check("Q4 MODE", "Q4 MODE experts 4 0"); err != nil {
		return err
	}
	if err = again.Check("QUIT", "BYE"); err != nil {
		return err
	}
	again.Close()
	return l.returned(ctx, key)
}
