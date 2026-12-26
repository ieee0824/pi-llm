package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// No serial, VGA or QEMU monitor. The ordinary Mac command receives exactly
// what it could receive on a cable. Only loopback accepts an ephemeral port.
func TestNucHeadless(t *testing.T) {
	if os.Getenv("NUC_HEADLESS") != "1" {
		t.Skip("make nuc-headless tests the separate receiver process")
	}
	runNucStandalone(t, nil)
}

func TestNucNVMe(t *testing.T) {
	if os.Getenv("NUC_NVME") != "1" {
		t.Skip("make nuc-nvme tests a 1 TB virtual disk and e1000")
	}
	runNucStandalone(t, nucSparseDisk)
}

func TestNucGPT(t *testing.T) {
	if os.Getenv("NUC_GPT") != "1" {
		t.Skip("make nuc-gpt tests a 1 TB GPT disk with a FAT32 ESP")
	}
	runNucStandalone(t, nucGPTDisk)
}

func runNucStandalone(t *testing.T, makeDisk func(*testing.T, string) string) {
	t.Chdir("../..")
	nvme := makeDisk != nil
	qemu, err := exec.LookPath("qemu-system-x86_64")
	if err != nil {
		t.Fatal(err)
	}
	code, vars, err := nucFirmware(qemu)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"info", "qwen"} {
		if !t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("build/nuc", "headless-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			root := filepath.Join("build/nuc/kit", name)
			t.Setenv("NUC_ESP", root)
			cfg, err := os.ReadFile(filepath.Join(root, "nuc.cfg"))
			if err != nil {
				t.Fatal(err)
			}
			vm := nucVM{ram: 1536, cpus: 4, usb: true, lan: true, config: strings.TrimSuffix(string(cfg), "\n")}
			if nvme {
				vm.ram, vm.usb = 65536, false
			}
			opts := []string{"nuc", "listen", "--addr", "127.0.0.1:0", "--trace"}
			limit := 90 * time.Second
			if name == "info" {
				opts = append(opts, "--info")
			} else {
				vm.model = filepath.Join(root, "model.sfm")
				opts = append(opts, "--length", "4", "1+1は？ 数字だけで答えて。")
				limit = 20 * time.Minute
			}
			if err := vm.stage(dir, vars); err != nil {
				t.Fatal(err)
			}
			var disk string
			if nvme {
				disk = makeDisk(t, dir)
			}
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			defer cancel()
			host := exec.CommandContext(ctx, "build/pillm", opts...)
			var output bytes.Buffer
			host.Stdout = &output
			diag, err := host.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := host.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if host.ProcessState == nil {
					cancel()
					host.Wait()
				}
			}()
			r := bufio.NewReader(diag)
			start, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			addr, err := netip.ParseAddrPort(strings.TrimPrefix(strings.TrimSpace(start), "NUC listening on "))
			if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 {
				t.Fatalf("listener failed: %q", start)
			}
			args := vm.args(dir, code, int(addr.Port()))
			for i, v := range args {
				if v == "-serial" {
					args[i+1] = "none"
				}
				if nvme {
					switch {
					case v == "-cpu":
						args[i+1] = "Nehalem-v1"
					case v == "-smp":
						args[i+1] = "4,sockets=1,cores=2,threads=2"
					case strings.HasPrefix(v, "if=none,id=esp,"):
						args[i] = disk
					case strings.HasPrefix(v, "virtio-net-pci,"):
						args[i] = "e1000,netdev=lan,bootindex=2"
					}
				}
			}
			var qerr bytes.Buffer
			guest := exec.CommandContext(ctx, qemu, args...)
			guest.Stderr = &qerr
			if err := guest.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { e := guest.Wait(); cancel(); done <- e }()
			report, readErr := io.ReadAll(io.LimitReader(r, 64<<10))
			err = host.Wait()
			cause := ctx.Err()
			cancel()
			vmErr := <-done
			t.Logf("TCP\n%soutput %q", report, output.String())
			if readErr != nil || err != nil || cause != nil {
				t.Fatalf("receiver=%v read=%v context=%v VM=%v %.500q", err, readErr, cause, vmErr, qerr.String())
			}
			want := []string{"READY pillm-nuc/1\n", "PONG\n", "BYE\n"}
			if name == "info" {
				want = append(want, " serial=0 ", " gop=0\n", "INFO PCI ethernet ", fmt.Sprintf("total_kib=%d ", vm.ram*1024), "DONE info\n")
				if nvme {
					want = append(want, "INFO PCI nvme ", "id=8086:100e ", " avx2_hw=0 ", "INFO MP total=4 enabled=4\n")
				} else {
					want = append(want, "INFO PCI usb ")
				}
			} else {
				want = append(want, "TOKEN 17 16 41637954 415d1455 32\n", "TOKEN 151645 10 416d9faa 414e97f5 -\n", "DONE eos\n")
				if output.String() != "2\n" {
					t.Errorf("wrong output")
				}
			}
			for _, w := range want {
				if !bytes.Contains(report, []byte(w)) {
					t.Errorf("missing %q", w)
				}
			}
		}) {
			return
		}
	}
}
