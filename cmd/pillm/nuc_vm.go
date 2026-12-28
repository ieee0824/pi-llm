package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	nucModel    = "build/qwen/boot/model.sfm"
	nucGuestTCP = "tcp 10.0.2.15 10.0.2.100 24041"
	nucReady    = "READY pillm-nuc/1"
)

func nucBootPath() string {
	root := os.Getenv("NUC_ESP")
	if root == "" {
		root = "build/nuc/guest"
	}
	return filepath.Join(root, "EFI", "BOOT", "BOOTX64.EFI")
}

type nucVM struct {
	ram, cpus int
	smtPair   bool      // test-only 2 cores with 2 logical CPUs each
	noAVX2    bool      // test-only CPU without YMM support
	banks     [2]string // test-only shared QEMU RAM backends, private temporary files
	usb, lan  bool
	display   bool   // synthetic PCI device for inventory tests, no visible window
	config    string // empty selects a read-only probe without the model
	model     string
}

func nucCopy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func nucFirmware(qemu string) (string, string, error) {
	dir := os.Getenv("NUC_QEMU_DATA")
	if dir == "" {
		real, err := filepath.EvalSymlinks(qemu)
		if err != nil {
			return "", "", err
		}
		dir = filepath.Join(filepath.Dir(real), "..", "share", "qemu")
	}
	code, vars := os.Getenv("NUC_OVMF_CODE"), os.Getenv("NUC_OVMF_VARS")
	if code == "" && vars == "" {
		code = filepath.Join(dir, "edk2-x86_64-code.fd")
		vars = filepath.Join(dir, "edk2-i386-vars.fd")
	}
	for _, path := range []string{code, vars} {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return "", "", fmt.Errorf("OVMF file %q missing, set NUC_OVMF_CODE and NUC_OVMF_VARS", path)
		}
	}
	return code, vars, nil
}

// Never attach a host volume or share writable OVMF variables across boots.
// Only a private, read-only FAT tree with the specified files is visible.
func (vm nucVM) stage(dir, vars string) error {
	root := filepath.Join(dir, "fat")
	if err := os.MkdirAll(filepath.Join(root, "EFI", "BOOT"), 0700); err != nil {
		return err
	}
	if err := nucCopy(vars, filepath.Join(dir, "vars.fd")); err != nil {
		return err
	}
	if err := nucCopy(nucBootPath(), filepath.Join(root, "EFI", "BOOT", "BOOTX64.EFI")); err != nil {
		return fmt.Errorf("run make nuc-efi: %w", err)
	}
	if vm.config == "" {
		return nil
	}
	if err := os.WriteFile(filepath.Join(root, "nuc.cfg"), []byte(vm.config+"\n"), 0600); err != nil {
		return err
	}
	if vm.model != "" {
		return nucCopy(vm.model, filepath.Join(root, "model.sfm"))
	}
	return nil
}

func (vm nucVM) args(dir, code string, port int) []string {
	machine, topology := "q35", strconv.Itoa(vm.cpus)
	cpu := "max"
	if vm.smtPair {
		topology = "4,sockets=1,cores=2,threads=2"
		cpu = "max,vendor=GenuineIntel"
	}
	if vm.noAVX2 {
		cpu = "Nehalem"
	}
	if vm.banks[0] != "" {
		machine += ",max-ram-below-4g=2G"
		topology = "4,sockets=2,cores=2,threads=1"
	}
	args := []string{
		"-nodefaults", "-no-reboot", "-machine", machine, "-accel", "tcg,thread=multi",
		"-cpu", cpu, "-smp", topology, "-m", strconv.Itoa(vm.ram),
		"-display", "none", "-vga", "none", "-monitor", "none", "-serial", "stdio",
		"-drive", "if=pflash,format=raw,unit=0,readonly=on,file=" + strings.ReplaceAll(code, ",", ",,"),
		"-drive", "if=pflash,format=raw,unit=1,file=" + dir + "/vars.fd",
		"-drive", "if=none,id=esp,file=fat:" + dir + "/fat,format=raw,readonly=on",
	}
	if vm.banks[0] != "" {
		for i, path := range vm.banks {
			mem := fmt.Sprintf("memory-backend-file,id=mem%d,size=%dM,mem-path=%s,share=on,prealloc=off", i, vm.ram/2, strings.ReplaceAll(path, ",", ",,"))
			node := fmt.Sprintf("node,nodeid=%d,memdev=mem%d,cpus=%d-%d", i, i, i*2, i*2+1)
			args = append(args, "-object", mem, "-numa", node)
		}
	}
	if vm.usb {
		args = append(args, "-device", "qemu-xhci,id=xhci", "-device", "usb-storage,bus=xhci.0,drive=esp,bootindex=1")
	} else {
		args = append(args, "-device", "nvme,drive=esp,serial=PILLM,bootindex=1")
	}
	if vm.display {
		args = append(args, "-device", "virtio-gpu-pci,romfile=")
	}
	if !vm.lan {
		return append(args, "-nic", "none")
	}
	// Putting the NIC on the boot list lets OVMF connect its driver before
	// starting the disk. SLIRP can only reach our ephemeral loopback port.
	fwd := "user,id=lan,restrict=on"
	if port != 0 {
		fwd += fmt.Sprintf(",guestfwd=tcp:10.0.2.100:24041-tcp:127.0.0.1:%d", port)
	}
	return append(args, "-netdev", fwd, "-device", "virtio-net-pci,romfile=,netdev=lan,bootindex=2")
}

// Ignore OVMF's own console escape sequences. A clean process exit without a
// guest success marker is not proof of a successful boot.
func nucConsole(r *bufio.Reader, want string, log io.Writer) error {
	for {
		s, err := readRecord(r, 8192)
		if err != nil {
			return fmt.Errorf("waiting for %s: %w", want, err)
		}
		if strings.HasPrefix(s, "NUC ") || s == nucReady {
			fmt.Fprintln(log, saraTerminal(s))
		}
		if s == want {
			return nil
		}
		if strings.HasPrefix(s, "NUC FAIL") || strings.HasPrefix(s, "NUC PANIC") ||
			strings.Contains(s, "Exception Type") || strings.Contains(s, "UiApp") || s == "NUC PASS" {
			return fmt.Errorf("UEFI: %.200q", s)
		}
	}
}

type nucSession func(*nucLink) error

func nucAccept(ctx context.Context, server *net.TCPListener, trace io.Writer, session nucSession) error {
	stop := context.AfterFunc(ctx, func() { server.Close() })
	defer stop()
	conn, err := server.AcceptTCP()
	if err != nil {
		return err
	}
	defer conn.Close()
	stopConn := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopConn()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return err
		}
	}
	link := &nucLink{in: bufio.NewReader(conn), out: conn, trace: trace}
	if err := link.expect(nucReady); err != nil {
		return err
	}
	return session(link)
}

func (vm nucVM) run(ctx context.Context, log, trace io.Writer, session nucSession) (err error) {
	qemu, err := exec.LookPath("qemu-system-x86_64")
	if err != nil {
		return err
	}
	code, vars, err := nucFirmware(qemu)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("build/nuc", "vm-")
	if err != nil {
		return fmt.Errorf("run make nuc-efi: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := vm.stage(dir, vars); err != nil {
		return err
	}
	var server *net.TCPListener
	var port int
	if vm.lan && session != nil {
		server, err = net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return err
		}
		defer server.Close()
		port = server.Addr().(*net.TCPAddr).Port
	}
	guestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(guestCtx, qemu, vm.args(dir, code, port)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		// An EFI return drops back to the firmware menu, not a power-off.
		cause := ctx.Err()
		cancel()
		cmd.Wait()
		if cause != nil {
			err = cause
		} else if err != nil && stderr.Len() > 0 {
			err = fmt.Errorf("%w (QEMU: %.500q)", err, stderr.String())
		}
	}()
	console := bufio.NewReader(out)
	if session != nil {
		if vm.lan {
			if err := nucConsole(console, "NUC TCP connected", log); err != nil {
				return err
			}
			if err := server.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
				return err
			}
			// SNP errors, firmware exceptions and AP timeouts are reported on
			// the console. A failed guest cannot finish the TCP exchange.
			// Buffer these final lines so both goroutines never share a writer.
			var end strings.Builder
			done := make(chan error, 1)
			go func() {
				err := nucConsole(console, "NUC PASS", &end)
				if err != nil {
					cancel()
				}
				done <- err
			}()
			linkErr := nucAccept(guestCtx, server, trace, session)
			if linkErr != nil {
				cancel()
			}
			bootErr := <-done
			fmt.Fprint(log, end.String())
			return errors.Join(linkErr, bootErr)
		} else {
			if err := nucConsole(console, nucReady, log); err != nil {
				return err
			}
			if err := session(&nucLink{in: console, out: in, trace: trace}); err != nil {
				return err
			}
		}
	}
	return nucConsole(console, "NUC PASS", log)
}
