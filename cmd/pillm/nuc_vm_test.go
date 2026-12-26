package main

import (
	"bytes"
	"context"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Read just one gate from the file using the Go packer's tensor directory.
func nucGateBytes(t *testing.T) (q.Tensor, []byte) {
	t.Helper()
	f, err := os.Open(nucModel)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, gate := range q.Layout() {
		if gate.Key != q.Layer(0, "mlp.gate_proj.weight") {
			continue
		}
		weights := gate.Rows * gate.Cols
		b := make([]byte, weights/2+4*weights/q.G)
		if _, err := f.ReadAt(b, int64(gate.Off)); err != nil {
			t.Fatal(err)
		}
		return gate, b
	}
	t.Fatal("no layer 0 gate")
	return q.Tensor{}, nil
}

// Visit columns first, accumulating each row in order. No guest offsets,
// simulated channel selectors, scale decoder or guest output are reused.
func nucGateReference(t *testing.T) string {
	t.Helper()
	gate, b := nucGateBytes(t)
	scales := b[gate.Scales-gate.Off:]
	sum := make([]float64, gate.Rows)
	for col := 0; col < gate.Cols; col++ {
		x := float64(col*37%251-125) / 128
		for row := 0; row < gate.Rows; row++ {
			g := (row*gate.Cols + col) / q.G
			scale := math.Float32frombits(q.LE.Uint32(scales[4*g:]))
			code := b[(row/16*gate.Cols/8+col/8)*64+row%16*4+col%4]
			if col%8 >= 4 {
				code >>= 4
			}
			sum[row] += float64(scale*float32(int(code&15)-8)) * x
		}
	}
	out := make([]byte, 4*gate.Rows)
	for i, v := range sum {
		q.LE.PutUint32(out[4*i:], math.Float32bits(float32(v)))
	}
	return fmt.Sprintf("NUC CRC gate=%08x output=%08x", crc32.ChecksumIEEE(b), crc32.ChecksumIEEE(out))
}

func nucCheckLayout(t *testing.T, log string, vm nucVM, crc string) {
	t.Helper()
	workers := "serial"
	if vm.cpus >= 3 {
		workers = "ap2"
	}
	for _, want := range []string{"NUC MODEL QW41 309012032 be34a60c", "NUC AUDIT gate=86246464 bytes=2723840 lines=42560 workers=" + workers, crc, "NUC AUDIT verified"} {
		if !strings.Contains(log, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	seen := map[uint64][]string{}
	for _, line := range strings.Split(log, "\n") {
		if !strings.HasPrefix(line, "NUC LAYOUT ") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 7 {
			t.Fatalf("malformed %q", line)
		}
		base, err := strconv.ParseUint(f[2], 0, 64)
		if err != nil || base%4096 != 0 {
			t.Fatalf("bad address %q", f[2])
		}
		seen[base] = append(seen[base], strings.Join(f[3:], " "))
	}
	var low, high int
	for addr, v := range seen {
		if addr < 1<<32 {
			low++
		} else {
			high++
		}
		if strings.Join(v, "/") != "Linear 21280 21280 rows=4864/Bit6 42560 21280 rows=4864/Xor8 21280 42560 rows=4864" {
			t.Errorf("unexpected layout %x %v", addr, v)
		}
	}
	wantHigh := 0
	if vm.ram > 4096 {
		wantHigh = 1
	}
	if low != 1 || high != wantHigh || strings.Contains(log, "NUC SKIP high-memory") != (wantHigh == 0) {
		t.Fatalf("locations low=%d high=%d for %d MiB", low, high, vm.ram)
	}
}

func nucBadFrames(l *nucLink) error {
	for _, pair := range [][2]string{
		{"?", "ERROR frame"}, {":0 31", "ERROR limit"}, {":4097 31", "ERROR limit"},
		{":1 ff", "ERROR utf8"}, {":1 0g", "ERROR input"}, {":1 1", "ERROR input"},
		{":1 " + strings.Repeat("31", 4096), "ERROR context"},
		{strings.Repeat("X", 33000), "ERROR frame"},
	} {
		if err := l.exchange(pair[0], pair[1]); err != nil {
			return err
		}
	}
	// Send two frames in three pieces, crossing a newline in the middle.
	for _, piece := range []string{"PI", "NG\nPIN", "G\n"} {
		if err := l.send(piece); err != nil {
			return err
		}
	}
	for range 2 {
		if err := l.expect("PONG"); err != nil {
			return err
		}
	}
	return nil
}

func TestNucVM(t *testing.T) {
	if os.Getenv("NUC_VM_TEST") != "1" {
		t.Skip("make nuc-test runs the firmware tests")
	}
	t.Chdir("../..")
	crc := nucGateReference(t)
	t.Log("Go reference", crc)
	normal := nucVM{ram: 1536, cpus: 2, model: nucModel}
	run := func(name string, vm nucVM, fail string, session nucSession) {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			var log bytes.Buffer
			err := vm.run(ctx, &log, &log, session)
			s := log.String()
			t.Log("\n" + s)
			if !strings.Contains(s, "NUC START x64-uefi\n") || !strings.Contains(s, "NUC CPU sse2=1 ") {
				t.Fatal("no x64 EFI boot", err)
			}
			if fail != "" {
				if err == nil || !strings.Contains(s, "NUC FAIL "+fail+"\n") || strings.Contains(s, "NUC PASS") || strings.Contains(s, nucReady) {
					t.Fatalf("expected failure %q, got %v", fail, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(s, "NUC PASS\n") {
				t.Fatal("no boot success")
			}
			if vm.config == "" && strings.Contains(s, "NUC READ") {
				t.Fatal("probe opened model")
			}
			if vm.config == "layout" || strings.HasPrefix(vm.config, "audit ") {
				nucCheckLayout(t, s, vm, crc)
			}
		})
	}
	run("probe", normal, "", nil)
	withNIC := normal
	withNIC.lan = true
	run("probe-with-NIC", withNIC, "", nil)
	noWorkers := normal
	noWorkers.config = "xor8 serial"
	run("not-enough-APs", noWorkers, "need two APs", nil)
	badConfig := normal
	badConfig.config = strings.Repeat("A", 256)
	run("oversize-config", badConfig, "config length", nil)
	badConfig.config = "tcp 10.0.2.15 10.1.0.15 24041"
	run("invalid-TCP-subnet", badConfig, "TCP /24", nil)
	usb := normal
	usb.usb, usb.config = true, "layout"
	run("usb-sequential", usb, "", nil)
	large := nucVM{ram: 65536, cpus: 4, model: nucModel, config: "audit serial"}
	run("64GiB-serial", large, "", func(l *nucLink) error {
		if err := l.exchange("PING", "PONG"); err != nil {
			return err
		}
		return l.exchange("QUIT", "BYE")
	})
	normal.config = nucGuestTCP
	run("missing-NIC", normal, "no SNP", nil)
	invalid := normal
	invalid.model = ""
	run("missing-model", invalid, "model open", nil)
	dir := t.TempDir()
	invalid.model = filepath.Join(dir, "short.sfm")
	if err := os.WriteFile(invalid.model, []byte(q.Magic), 0600); err != nil {
		t.Fatal(err)
	}
	run("truncated-model", invalid, "model length", nil)
	// Never modify or link to the source model.
	invalid.model = filepath.Join(dir, "copy.sfm")
	if err := nucCopy(nucModel, invalid.model); err != nil {
		t.Fatal(err)
	}
	flip := func(off int64) {
		f, err := os.OpenFile(invalid.model, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var b [1]byte
		if _, err := f.ReadAt(b[:], off); err != nil {
			t.Fatal(err)
		}
		b[0] ^= 1
		if _, err := f.WriteAt(b[:], off); err != nil {
			t.Fatal(err)
		}
	}
	flip(0)
	run("bad-header", invalid, "model header", nil)
	flip(0)
	flip(q.Size - 1)
	run("bad-crc", invalid, "model crc32", nil)
	normal.lan = true
	run("tcp-recovery", normal, "", func(l *nucLink) error {
		if err := nucBadFrames(l); err != nil {
			return err
		}
		return l.exchange("QUIT", "BYE")
	})
}

func TestNucInventory(t *testing.T) {
	if os.Getenv("NUC_VM_TEST") != "1" {
		t.Skip("make nuc-test runs the model-free boots")
	}
	t.Chdir("../..")
	for _, tc := range []struct {
		name         string
		ram          int
		usb, display bool
	}{
		{"USB", 1536, true, false}, {"NVMe-display", 65536, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := nucVM{ram: tc.ram, usb: tc.usb, display: tc.display, cpus: 4, lan: true, config: "info " + nucGuestTCP}
			var wire, console bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			err := vm.run(ctx, &console, &wire, func(l *nucLink) error {
				if err := l.exchange("PING", "PONG"); err != nil {
					return err
				}
				var received strings.Builder
				if err := l.inventory(&received); err != nil {
					return err
				}
				s := received.String()
				for _, want := range []string{"CPU sse2=1 ", "MEMORY conventional_mib=", "MP total=4 enabled=4", "PCI ethernet ", fmt.Sprintf(" unknown=0 total_kib=%d ", tc.ram*1024)} {
					if !strings.Contains(s, want) {
						t.Errorf("missing %q", want)
					}
				}
				if strings.Contains(s, "PCI nvme ") == tc.usb || strings.Contains(s, "PCI usb ") != tc.usb || strings.Contains(s, "PCI display ") != tc.display {
					t.Errorf("wrong device classes")
				}
				return l.exchange("QUIT", "BYE")
			})
			t.Logf("console\n%sTCP\n%s", console.String(), wire.String())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(console.String(), "NUC READ") || !strings.Contains(console.String(), "NUC PASS") {
				t.Fatal("expected a complete boot without opening a model")
			}
		})
	}
}

// Exercise the same EFI, config bytes and model as the two local handoff
// trees. QEMU sees only the private FAT copy, even in this test.
func TestNucKit(t *testing.T) {
	if os.Getenv("NUC_VM_TEST") != "1" {
		t.Skip("make nuc-test checks the USB trees")
	}
	t.Chdir("../..")
	for _, name := range []string{"info", "qwen"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("build/nuc/kit", name)
			t.Setenv("NUC_ESP", dir)
			cfg, err := os.ReadFile(filepath.Join(dir, "nuc.cfg"))
			if err != nil {
				t.Fatal(err)
			}
			vm := nucVM{ram: 1536, cpus: 4, lan: true, usb: true, config: strings.TrimSuffix(string(cfg), "\n")}
			model := filepath.Join(dir, "model.sfm")
			if name == "qwen" {
				vm.model = model
			} else if _, err := os.Stat(model); !os.IsNotExist(err) {
				t.Fatal("inventory should not need a model")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			var log, output bytes.Buffer
			info := name == "info"
			err = vm.run(ctx, &log, nil, nucTalk(ctx, strings.NewReader(""), &output, &log, "", 4, !info, info))
			t.Logf("\n%s%s", log.String(), output.String())
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(log.String(), "NUC PONG\n") || !strings.HasSuffix(log.String(), "NUC PASS\n") || strings.Contains(log.String(), "NUC MODEL QW41 309012032 be34a60c\n") == info || strings.Contains(output.String(), "PCI ethernet ") != info {
				t.Fatal("bad kit result")
			}
		})
	}
}
