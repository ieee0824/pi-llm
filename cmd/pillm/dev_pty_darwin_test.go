package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// Drive a real macOS pseudo-terminal, with the ARM guest as its peer. This
// exercises the Darwin serial adapter but does not exercise physical USB.
func TestDevPTYQEMU(t *testing.T) {
	if os.Getenv("SARA_DEV_TEST_PTY") != "1" {
		t.Skip("requires a previous kernel and a default build")
	}
	root(t)
	bin, err := exec.LookPath("qemu-system-arm")
	if err != nil {
		t.Fatal(err)
	}
	target, err := openDevImage(devKernelPath)
	if err != nil {
		t.Fatal(err)
	}
	old, err := openDevImage(os.Getenv("SARA_DEV_SIM_PREVIOUS"))
	if err != nil {
		t.Fatal(err)
	}
	if target.id == old.id || target.layout != old.layout || target.model != old.model {
		t.Fatal("need two different kernels with the same packed weights")
	}
	f, err := openDevModel(filepath.Join(filepath.Dir(devKernelPath), "model.sfm"), old.model)
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	guest, err := startDevSim(t.Context(), bin, old, f, false, false, &log)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(guest.close)
	master, path := testPTYPair(t)
	fd, err := unix.Dup(master)
	if err != nil {
		t.Fatal(err)
	}
	unix.CloseOnExec(fd)
	tty := os.NewFile(uintptr(fd), "test-pty")
	defer tty.Close()
	opened := 0
	open := func(fn func(*device) error) error {
		opened++
		if opened != 1 {
			return fmt.Errorf("unexpected reopen")
		}
		return withPiPort(path, func(rw io.ReadWriter) error {
			// Start forwarding only after withPort has disabled echo.
			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(guest.device, tty); done <- struct{}{} }()
			go func() { _, _ = io.Copy(tty, guest.reader); done <- struct{}{} }()
			defer func() {
				guest.cancel()
				tty.Close()
				for i := 0; i < 2; i++ {
					select {
					case <-done:
					case <-time.After(3 * time.Second):
						t.Error("serial adapter did not stop")
						return
					}
				}
			}()
			d := device{rw, bufio.NewReaderSize(rw, 16384)}
			if e := fn(&d); e != nil {
				return e
			}
			// Exercise CPU inference only. QEMU has no VideoCore GPU.
			answer, e := d.saraGenerate(":~F6 日本の首都はどこですか。\n", &log, false)
			if e != nil {
				return e
			}
			if answer.text != "日本の首都は東京です。" {
				return fmt.Errorf("bad answer %q", answer.text)
			}
			v, e := d.devWait(&log)
			if e != nil {
				return e
			}
			if !v.valid || v.phase != "idle" || v.source != "ram" || v.image != target.id.crc || v.model != target.model {
				return fmt.Errorf("unexpected post-update state: %+v", v)
			}
			return nil
		})
	}
	const queries = 128
	var in io.Reader = strings.NewReader(strings.Repeat("/status\n", queries) + "/plan\n/reload\n/quit\n")
	swaps := 0
	if os.Getenv("SARA_DEV_TEST_PTY_LOOPS") == "1" {
		swaps = 32
		in = ptyReloadSteps(t, &log, old, target, queries, swaps)
	}
	err = devTalk([]string{"chat", "--keep-open", "--ram"}, in, &log, open)
	if err != nil || opened != 1 || strings.Count(log.String(), "model reused, 0 bytes sent") != 1+swaps ||
		strings.Count(log.String(), "RAM unchanged, 0 bytes sent") != 1+swaps ||
		strings.Count(log.String(), "action=keep") != 1+swaps ||
		strings.Count(log.String(), fmt.Sprintf("source=ram image_crc=%08x", target.id.crc)) < queries {
		t.Fatalf("PTY chat opens=%d: %v\n%s", opened, err, log.String()[max(0, log.Len()-1800):])
	}
	t.Logf("PASS Darwin PTY opens=%d status=%d initial=%08x updated=%08x weights=%08x bytes_sent=0 plan=keep reload=keep CPU=日本の首都は東京です。", opened, queries, old.id.crc, target.id.crc, target.model.crc)
}

// Install the fixtures in an isolated project tree. Only links under
// t.TempDir change. No live build or volume is a destination.
func ptyReloadSteps(t *testing.T, log *bytes.Buffer, old, target devImage, queries, swaps int) io.Reader {
	t.Helper()
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	previous, err := filepath.Abs(os.Getenv("SARA_DEV_SIM_PREVIOUS"))
	if err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(here, devKernelPath)
	boot := filepath.Dir(devKernelPath)
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(boot, 0700); err != nil {
		t.Fatal(err)
	}
	link := func(from, to string) {
		t.Helper()
		if err := os.Symlink(from, to+".partial"); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(to+".partial", to); err != nil {
			t.Fatal(err)
		}
	}
	assets := filepath.Join(boot, "..", "assets")
	link(filepath.Join(here, assets), assets)
	link(filepath.Join(here, boot, "model.sfm"), filepath.Join(boot, "model.sfm"))
	link(current, devKernelPath)
	start := 0
	check := func(k devImage, i int) {
		t.Helper()
		got := log.String()[start:]
		id := fmt.Sprintf("source=ram image_crc=%08x model_bytes=%d model_crc=%08x valid=true phase=idle",
			k.id.crc, k.model.size, k.model.crc)
		if strings.Count(got, "model reused, 0 bytes sent") != 1 || strings.Count(got, "RAM unchanged, 0 bytes sent") != 1 ||
			strings.Count(got, "RAM ready") != 1 || strings.Count(got, "action=keep") != 1 ||
			!strings.Contains(got, "pack_us=0 verify_us=") || !strings.Contains(got, "packed_crc=e6d9b407") ||
			!strings.Contains(got, id) || strings.Contains(got, "verify_us=0 ") {
			t.Fatalf("handoff %d: %s", i, got)
		}
		t.Logf("PASS handoff=%d image=%08x weights=%08x sent_model=0 same_build=keep crc=e6d9b407", i, k.id.crc, k.model.crc)
		start = log.Len()
	}
	repeat := "/status\n/plan\n/reload\n"
	steps := simSteps{func() string { return strings.Repeat("/status\n", queries) + "/plan\n/reload\n" }}
	for i := 1; i <= swaps; i++ {
		before, next := target, previous
		if i%2 == 0 {
			before, next = old, current
		}
		steps = append(steps, func() string {
			check(before, i-1)
			if i == swaps/2 {
				link(current+".missing", devKernelPath)
				return "/reload\n/status\n"
			}
			link(next, devKernelPath)
			return "/plan\n/reload\n" + repeat
		})
		if i == swaps/2 {
			steps = append(steps, func() string {
				got := log.String()[start:]
				if !strings.Contains(got, "RAMは変更していません") ||
					!strings.Contains(got, fmt.Sprintf("source=ram image_crc=%08x", before.id.crc)) ||
					strings.Contains(got, "kernel bytes=") {
					t.Fatal("did not retain the old firmware", got)
				}
				t.Log("PASS incomplete build retained the running firmware")
				start = log.Len()
				link(next, devKernelPath)
				return "/plan\n/reload\n" + repeat
			})
		}
	}
	steps = append(steps, func() string { check(target, swaps); return "/quit\n" })
	return &steps
}
