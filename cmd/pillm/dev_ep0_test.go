package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Test the actual ARM FIFO decoder against scripted controller events. A
// successful serial QEMU inference alone does not exercise the USB endpoints.
func TestDevEP0QEMU(t *testing.T) {
	if os.Getenv("SARA_EP0_TEST") != "1" {
		t.Skip("make test-sarashina-ep0")
	}
	for _, retry := range []bool{false, true} {
		name, want := "before", "ARM EP0 0=64 1=0 2=0 16=0 255=0"
		if retry {
			name, want = "retry", "ARM EP0 0=64 1=64 2=64 16=64 255=64\nFIFO 4845 4845 4845 4845"
		}
		t.Run(name, func(t *testing.T) {
			var flags []string
			if retry {
				flags = []string{"-DSARA_EP0"}
			}
			lines := runARMFixture(t, name, "cmd/pillm/testdata/ep0.c", "END EP0", 25*time.Second, flags...)
			if got := strings.Join(lines, "\n"); got != want+"\nerrors=0\nEND EP0" {
				t.Fatalf("unexpected EP0 transcript %q", got)
			}
		})
	}
}

// Build a no-OS ARM binary using the same entry point and linker as the
// firmware. Read one bounded test transcript through PL011. No host devices.
func runARMFixture(t *testing.T, name, source, end string, limit time.Duration, flags ...string) []string {
	t.Helper()
	ld := os.Getenv("LD_LLD")
	if ld == "" {
		ld = "ld.lld"
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	dir := t.TempDir()
	build := func(tool string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Dir = "../.."
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", tool, err, out)
		}
	}
	arm := []string{"--target=arm-none-eabi", "-mcpu=arm1176jzf-s", "-mfpu=vfp", "-mfloat-abi=hard"}
	start := filepath.Join(dir, "start.o")
	obj := filepath.Join(dir, "fixture.o")
	elf := filepath.Join(dir, "kernel.elf")
	img := filepath.Join(dir, "kernel.img")
	build("clang", append(arm, "-c", "start.S", "-o", start)...)
	args := append(arm, "-O3", "-ffreestanding", "-Wall", "-Wextra", "-Werror", "-Wno-unused-function", "-I.")
	args = append(args, flags...)
	build("clang", append(args, "-c", source, "-o", obj)...)
	build(ld, "--gc-sections", "-T", "link.ld", start, obj, "-o", elf)
	build("llvm-objcopy", "-O", "binary", elf, img)
	cmd := exec.CommandContext(ctx, "qemu-system-arm", "-M", "raspi0", "-display", "none",
		"-monitor", "none", "-serial", "stdio", "-nic", "none", "-bios", img)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var lines []string
	scan := bufio.NewScanner(out)
	for scan.Scan() {
		line := scan.Text()
		if len(lines) >= 64 {
			break
		}
		fmt.Println(name, line)
		lines = append(lines, line)
		if line == end {
			break
		}
	}
	cancel()
	_ = cmd.Wait() // firmware idles in WFI after the sentinel
	if len(lines) == 0 || lines[len(lines)-1] != end || scan.Err() != nil {
		t.Fatalf("incomplete ARM transcript %q (%v)\n%s", lines, scan.Err(), stderr.String())
	}
	return lines
}
