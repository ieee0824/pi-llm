// Run "go run ./experiments/2026-12-22-usb-reload sim" from the repository root.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

const (
	dir    = "build/usb-reload"
	rain64 = "936064f1febe2db68e078f1045d9c48f7b9654d34b5fa98b43c92a801d63bd22"
)

var statsLine = regexp.MustCompile(`^\[stats tokens=([0-9]+) us=([1-9][0-9]*)\]$`)

func simulation(mode string, table io.Writer) error {
	args := []string{"-M", "raspi0", "-accel", "tcg,thread=single", "-display", "none", "-serial", "stdio", "-bios", dir + "/sim.img"}
	if mode == "icount" {
		args = append(args, "-icount", "shift=0,sleep=off", "-rtc", "clock=vm")
	}
	log, err := os.Create(dir + "/" + mode + ".log")
	if err != nil {
		return err
	}
	defer log.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qemu-system-arm", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { cancel(); cmd.Wait() }()
	scan := bufio.NewScanner(io.TeeReader(out, log))
	expect := func(want string) error {
		if !scan.Scan() {
			return fmt.Errorf("missing %s: %v, %v", want, scan.Err(), ctx.Err())
		}
		if scan.Text() != want {
			return fmt.Errorf("got %q, expected %q", scan.Text(), want)
		}
		return nil
	}
	for i := 0; i < 10; i++ {
		if i == 7 {
			if err := expect("reload ok d9576d94"); err != nil {
				return err
			}
		}
		if err := expect("pi-llm / pixel-a"); err != nil {
			return err
		}
		if !scan.Scan() || fmt.Sprintf("%x", sha256.Sum256([]byte(scan.Text()+"\n"))) != rain64 {
			return fmt.Errorf("run %d output mismatch: %q", i, scan.Text())
		}
		if !scan.Scan() {
			return fmt.Errorf("missing stats %d", i)
		}
		m := statsLine.FindStringSubmatch(scan.Text())
		if len(m) != 3 || m[1] != "64" {
			return fmt.Errorf("bad stats %q", scan.Text())
		}
		us, err := strconv.Atoi(m[2])
		if err != nil {
			return err
		}
		if err := expect("[done]"); err != nil {
			return err
		}
		group := "warmup"
		if i > 0 {
			group = []string{"baseline", "control", "reload"}[(i-1)/3]
		}
		fmt.Fprintf(table, "%s,%d,%s,64,%d\n", mode, i, group, us)
	}
	return expect("simulation done")
}

func runSim() error {
	csv, e := os.Create(dir + "/sim.csv")
	if e != nil {
		return e
	}
	defer csv.Close()
	out := io.MultiWriter(os.Stdout, csv)
	fmt.Fprintln(out, "mode,run,phase,tokens,us")
	for _, mode := range []string{"icount", "normal"} {
		if e := simulation(mode, out); e != nil {
			return e
		}
	}
	return nil
}
