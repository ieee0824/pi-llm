//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Signal only the child CLI that we own. Its QEMU inherits the CLI's
// stderr. Reaching EOF before the guard expires checks that the guest
// also relinquished that pipe. The test leaves the input pipe open to
// distinguish cancellation at a prompt from a normal end of input.
func TestDevSimProcessExit(t *testing.T) {
	if os.Getenv("SARA_DEV_SIM_TEST") != "1" {
		t.Skip("make test-sarashina-sim")
	}
	root(t)
	for _, tc := range []struct {
		name, input, marker string
		sig                 os.Signal
	}{
		{"snapshot", "", "検査中。", syscall.SIGTERM},
		{"prompt", "", "あなた > ", os.Interrupt},
		{"generating", "日本の首都はどこですか。\n", "処理中（CPU）", os.Interrupt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "./build/pillm", "dev", "sim", "--prepack", "--length", "6")
			cmd.Env = append(os.Environ(), "TMPDIR="+dir)
			in, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer in.Close()
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			cmd.Stderr = cmd.Stdout
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer context.AfterFunc(ctx, func() { out.Close() })()
			defer func() {
				if cmd.ProcessState == nil {
					cancel()
					_ = cmd.Wait()
				}
			}()
			if _, err = io.WriteString(in, tc.input); err != nil {
				t.Fatal(err)
			}
			r := bufio.NewReader(out)
			var got strings.Builder
			for !strings.HasSuffix(got.String(), tc.marker) {
				b, err := r.ReadByte()
				if err != nil || got.Len() > 16384 {
					t.Fatalf("never reached marker %q: %v %s", tc.marker, err, got.String())
				}
				got.WriteByte(b)
			}
			if err = cmd.Process.Signal(tc.sig); err != nil {
				t.Fatal(err)
			}
			rest, readErr := io.ReadAll(io.LimitReader(r, 16384))
			err = cmd.Wait()
			var exit *exec.ExitError
			if ctx.Err() != nil || readErr != nil || !errors.As(err, &exit) || exit.ExitCode() != 1 ||
				!strings.Contains(string(rest), "QEMUの処理を中断しました") {
				t.Fatalf("signal=%s read=%v wait=%v deadline=%v result=%q", tc.sig, readErr, err, ctx.Err(), rest)
			}
			files, e := filepath.Glob(filepath.Join(dir, "pillm-sim-*"))
			if e != nil || len(files) != 0 {
				t.Fatalf("snapshot cleanup: %v %v", files, e)
			}
			t.Logf("PASS %s: child stopped, output reached EOF, no snapshots left", tc.sig)
		})
	}
}
