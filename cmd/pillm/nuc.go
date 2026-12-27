package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"
)

const nucUsage = `pillm nuc sim [--usb] [--memory MiB] [--serial] [--probe | --info | --layout | --ping] [--audit] [--split bit6|xor8] [--trace] [--length N] [--] [PROMPT]
pillm nuc listen --addr PRIVATE_IP:PORT [--info | --ping] [--trace] [--length N] [--] [PROMPT]`

func nucTalk(ctx context.Context, in io.Reader, out, status io.Writer, prompt string, limit int, ping, info bool) nucSession {
	return func(l *nucLink) error {
		if err := l.exchange("PING", "PONG"); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC PONG")
		if l.trace == nil {
			l.progress = status
		}
		if info {
			if err := l.inventory(out); err != nil {
				return err
			}
			return l.exchange("QUIT", "BYE")
		}
		ask := func(s string) error {
			_, err := l.ask(s, limit, out)
			if err == nil {
				_, err = fmt.Fprintln(out)
			}
			return err
		}
		if !ping && prompt != "" {
			if err := ask(prompt); err != nil {
				return err
			}
		} else if !ping {
			fmt.Fprintln(status, "1行ごとに独立した質問を送信します。/quit で終了します。")
			sc := bufio.NewScanner(in)
			for {
				fmt.Fprint(status, "> ")
				ready := make(chan bool, 1)
				go func() { ready <- sc.Scan() }()
				select {
				case <-ctx.Done():
					return ctx.Err()
				case ok := <-ready:
					if !ok || sc.Text() == "/quit" {
						if err := sc.Err(); err != nil {
							return err
						}
						return l.exchange("QUIT", "BYE")
					}
					if sc.Text() == "" {
						continue
					}
					if err := ask(sc.Text()); err != nil {
						if errors.Is(err, errNucQuestion) {
							fmt.Fprintln(status, err)
							continue
						}
						return err
					}
				}
			}
		}
		return l.exchange("QUIT", "BYE")
	}
}

// The single-peer transport is for a trusted, isolated cable. No wildcard
// listener, DNS resolution, unsolicited logs or automatic interface changes.
func nucAddress(s string) (*net.TCPAddr, error) {
	h, p, err := net.SplitHostPort(s)
	ip := net.ParseIP(h).To4()
	port, e := strconv.ParseUint(p, 10, 16)
	if err != nil || e != nil || port == 0 && !ip.IsLoopback() || strings.Contains(h, ":") || ip == nil ||
		!(ip.IsPrivate() || ip.IsLoopback()) || ip[3] == 0 || ip[3] == 255 {
		return nil, fmt.Errorf("--addr needs a private IPv4 address and port, e.g. 192.168.50.1:24041")
	}
	return &net.TCPAddr{IP: ip, Port: int(port)}, nil
}

func nucCommand(args []string, in io.Reader, out, status io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(out, nucUsage)
		return nil
	}
	sim := args[0] == "sim"
	if !sim && args[0] != "listen" {
		return fmt.Errorf("usage: %s", nucUsage)
	}
	set := flag.NewFlagSet("pillm nuc "+args[0], flag.ContinueOnError)
	set.SetOutput(status)
	var addr, split string
	var vm nucVM
	var probe, layout, serial, audit bool
	if sim {
		set.StringVar(&split, "split", "", "verify every FFN gate on two APs with bit6 or xor8 placement")
		set.BoolVar(&probe, "probe", false, "inspect firmware without a model")
		set.BoolVar(&layout, "layout", false, "check the first layer's gate, then exit")
		set.BoolVar(&audit, "audit", false, "also check the gate before connecting")
		set.BoolVar(&serial, "serial", false, "disable networking and use the emulated UART")
		set.BoolVar(&vm.usb, "usb", false, "use virtual USB storage instead of NVMe")
		set.IntVar(&vm.ram, "memory", 5120, "guest RAM in MiB (1024..65536)")
	} else {
		set.StringVar(&addr, "addr", "", "Mac IPv4 address:port on an isolated link")
	}
	info := set.Bool("info", false, "receive firmware inventory over the link without a model")
	ping := set.Bool("ping", false, "test the link without inference")
	trace := set.Bool("trace", false, "print all incoming protocol records to stderr")
	limit := set.Int("length", 5, "maximum predictions including EOS")
	timeout := set.Duration("timeout", 60*time.Minute, "absolute session time limit")
	if err := set.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	prompt := set.Arg(0)
	switch {
	case *timeout <= 0:
		return fmt.Errorf("--timeout must be positive")
	case *limit < 1 || *limit > qwen4096.maxOutput():
		return fmt.Errorf("--length must be 1..%d", qwen4096.maxOutput())
	case sim && (vm.ram < 1024 || vm.ram > 65536):
		return fmt.Errorf("--memory must be 1024..65536 MiB")
	case split != "" && split != "bit6" && split != "xor8":
		return fmt.Errorf("--split must be bit6 or xor8")
	case (probe || layout || *ping || *info) && split != "", probe && layout, (probe || layout) && (*ping || audit || *info), *info && (*ping || audit):
		return fmt.Errorf("incompatible diagnostic options")
	case set.NArg() > 1, set.NArg() == 1 && (prompt == "" || *ping || probe || layout || *info):
		return fmt.Errorf("usage: %s", nucUsage)
	}
	if prompt != "" {
		if _, err := qwenFrame(prompt, *limit); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	var log io.Writer
	if *trace {
		log = status
	}
	talk := nucTalk(ctx, in, out, status, prompt, *limit, *ping, *info)
	if !sim {
		a, err := nucAddress(addr)
		if err != nil {
			return err
		}
		server, err := net.ListenTCP("tcp4", a)
		if err != nil {
			return err
		}
		defer server.Close()
		fmt.Fprintln(status, "NUC listening on", server.Addr())
		return nucAccept(ctx, server, log, talk)
	}
	vm.cpus, vm.model, vm.lan = 4, nucModel, !serial && !layout
	switch {
	case probe:
		talk = nil
	case layout:
		vm.config, talk = "layout", nil
	case serial:
		vm.config = "serial"
	default:
		vm.config = nucGuestTCP
	}
	if *info {
		vm.config, vm.model = "info "+vm.config, ""
	}
	if split != "" {
		vm.config = split + " " + vm.config
	}
	if audit {
		vm.config = "audit " + vm.config
	}
	return vm.run(ctx, status, log, talk)
}
