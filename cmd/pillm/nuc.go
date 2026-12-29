package main

import (
	"bufio"
	"context"
	"encoding/json"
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

const nucUsage = `pillm nuc sim [--usb] [--memory MiB] [--serial] [--probe | --info | --layout | --ping] [--audit] [--split bit6|xor8] [--trace] [--timing] [--code] [--instructions TEXT] [--length N] [--] [PROMPT]
pillm nuc listen --addr PRIVATE_IP:PORT [--info | --ping | --cpu-fast] [--trace] [--timing] [--code] [--instructions TEXT] [--length N] [--] [PROMPT]
pillm nuc {listen --addr PRIVATE_IP:PORT [--peer NUC_IP] | sim} --ram [--model PATH] [--kernel ` + nucKernels + `] [--port ` + nucPorts + `] [--attention ` + nucAttentionModes + `] [--swiglu ` + nucGates + `] [--draft MAX:PERCENT[:MODE]] [--reuse] [--trace] [--timing] [--code] [--instructions TEXT] [--length N] [--] [PROMPT]
pillm nuc pack --out NEW.sfm [QW41.sfm]`

// Keep code generation opt-in, with the same chat template and greedy
// decoding as ordinary questions. The prefix itself can share the KV cache.
const nucCodePrefix = "Return only the requested code. No comments, examples or explanations. Keep it concise. Check units, boundary conditions and the exact return type.\n"

func (r nucRAM) question(s string) string {
	if r.instructions != "" {
		s = r.instructions + "\n" + s
	}
	if r.code {
		return nucCodePrefix + s
	}
	return s
}

func nucTalk(ctx context.Context, in io.Reader, out, status io.Writer, prompt string, limit int, ping, info bool) nucSession {
	return (nucRAM{}).talk(ctx, in, out, status, prompt, limit, ping, info)
}

func (ram nucRAM) talk(ctx context.Context, in io.Reader, out, status io.Writer, prompt string, limit int, ping, info bool) nucSession {
	return func(l *nucLink) error {
		if err := l.exchange("PING", "PONG"); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC PONG")
		if l.trace == nil {
			l.progress = status
		}
		if ram.timing {
			l.timing = status
		}
		if ram.enabled {
			if err := ram.start(l, status); err != nil {
				return err
			}
		}
		if info {
			if err := l.inventory(out); err != nil {
				return err
			}
			return l.exchange("QUIT", "BYE")
		}
		ask := func(s string) error {
			answer, err := l.ask(ram.question(s), limit, out)
			if err == nil {
				_, err = fmt.Fprintln(out)
			}
			if err == nil && ram.fourGroups != 0 {
				err = l.checkFour(ram.fourGroups, len(answer.Tokens), status)
			}
			return err
		}
		if !ping && prompt != "" {
			if err := ask(prompt); err != nil {
				return err
			}
		} else if !ping {
			fmt.Fprintln(status, "1行ごとに独立した質問を送信します。/quit で終了します。")
			if ram.fourGroups != 0 {
				fmt.Fprintln(status, "/status   /stats   /avx   /pool   /ports   /attnstats   /glustats   /clock   /vstate   /ask JSON")
				fmt.Fprintln(status, "GPU実験中は /detach と /quit のどちらもモデルを保持して切断します。")
			} else if ram.cpuFast {
				fmt.Fprintln(status, "/status   /stats   /avx   /pool   /ports   /attnstats   /glustats   /clock   /vstate   /ask JSON")
				fmt.Fprintln(status, "CPU高速モードです。/detach でモデルを保持したまま切断します。")
			} else if ram.enabled {
				fmt.Fprintln(status, "/load PATH   /status   /swap   /kernel "+nucKernels+"   /stats   /avx   /poolcheck   /pool   /port NAME   /ports   /microcheck   /vnnicheck   /shadow on|off   /shadowstats   /attention NAME   /attnstats   /attnmicro NAME KEYS   /swiglu NAME   /glustats   /glumicro NAME   /micro NAME N SIZE   /topo   /clock   /vstate   /contend NAME SIZE GROUP   /info   /ask JSON")
				if !ram.sim {
					fmt.Fprintln(status, "/detach でモデルを保持したまま切断します。")
				}
			}
			sc := bufio.NewScanner(in)
			for {
				fmt.Fprint(status, "> ")
				ready := make(chan bool, 1)
				go func() { ready <- sc.Scan() }()
				select {
				case <-ctx.Done():
					return ctx.Err()
				case ok := <-ready:
					if !ok || sc.Text() == "/quit" || ram.enabled && !ram.sim && sc.Text() == "/detach" {
						if err := sc.Err(); err != nil {
							return err
						}
						return ram.end(l, ok && sc.Text() == "/quit")
					}
					if sc.Text() == "" {
						continue
					}
					question := sc.Text()
					if encoded, ok := strings.CutPrefix(question, "/ask "); ram.enabled && ok {
						question = ""
						if err := json.Unmarshal([]byte(encoded), &question); err != nil || question == "" {
							fmt.Fprintln(status, "/ask には空でないJSON文字列を指定してください。")
							continue
						}
					} else if ram.enabled && strings.HasPrefix(question, "/") {
						if err := ram.command(l, question, out, status); err != nil {
							if !errors.Is(err, errNucRAM) {
								return err
							}
							fmt.Fprintln(status, err)
						}
						continue
					}
					if err := ask(question); err != nil {
						if errors.Is(err, errNucQuestion) {
							fmt.Fprintln(status, err)
							continue
						}
						return err
					}
				}
			}
		}
		return ram.end(l, false)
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
	if args[0] == "pack" {
		return nucPack(args[1:], out, status)
	}
	sim := args[0] == "sim"
	if !sim && args[0] != "listen" {
		return fmt.Errorf("usage: %s", nucUsage)
	}
	set := flag.NewFlagSet("pillm nuc "+args[0], flag.ContinueOnError)
	set.SetOutput(status)
	var addr, split, peer string
	ram := nucRAM{sim: sim}
	set.BoolVar(&ram.enabled, "ram", false, "receive models in RAM over a direct Ethernet link")
	set.BoolVar(&ram.reuse, "reuse", false, "reuse the previous input's matching KV prefix in this RAM session")
	set.BoolVar(&ram.code, "code", false, "request concise code and check units, boundaries and return type (default --length 128)")
	set.StringVar(&ram.instructions, "instructions", "", "prepend common user instructions to each prompt (combine with --reuse to share input computation)")
	set.BoolVar(&ram.timing, "timing", false, "report latency and predictions/s on stderr, also output tokens/s excluding EOS without --trace")
	set.StringVar(&ram.model, "model", "", "send QW41/QW4B model over Ethernet (implies --ram)")
	set.StringVar(&ram.kernel, "kernel", "", nucKernels+" (implies --ram, defaults to tile with --model)")
	if !sim {
		set.StringVar(&ram.residentCRC, "resident-crc", "", "require this resident 3B QW41 CRC32 and --kernel, preserve prepared panels with --port")
		set.BoolVar(&ram.cpuFast, "cpu-fast", false, "opt-in CPU-only QW41 3B profile with the code proposal heads")
		set.IntVar(&ram.fourGroups, "four-groups", 0, "prequalified NUC 3B only, GPU groups of 128 rows for width 4 (0 disables)")
	}
	set.StringVar(&ram.swiglu, "swiglu", "", "3B QW41 SwiGLU with --port: "+nucGates)
	set.StringVar(&ram.attention, "attention", "", "3B QW41 grouped attention with --port: "+nucAttentionModes)
	set.StringVar(&ram.port, "port", "", "3B QW41 AVX2 or VNNI comparison: "+nucPorts)
	set.StringVar(&ram.draft, "draft", "", "1.5B or 3B with matching guide: maximum guessed tokens and minimum classifier probability in percent (default 3:55), or 1:PERCENT:head|prefer|blend, 1:100:single; 3B with extra heads: 2:P:dep-A-B / 3:P:dep-A-B-C (also ind)")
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
		set.StringVar(&peer, "peer", "", "RAM-mode NUC IPv4 address (default 10.0.2.15)")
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
	if ram.cpuFast && (*ping || *info) {
		return errors.New("--cpu-fast requires inference")
	}
	if (ram.code || ram.instructions != "") && (*ping || probe || layout || *info) {
		return errors.New("--code and --instructions require inference")
	}
	if ram.code {
		explicit := false
		set.Visit(func(f *flag.Flag) {
			if f.Name == "length" {
				explicit = true
			}
		})
		if !explicit {
			*limit = 128
		}
	}
	prompt := set.Arg(0)
	if ram.cpuFast {
		ram.cpuDefaults()
	}
	if err := ram.checkPort(); err != nil {
		return err
	}
	if _, err := ram.draftCommand(); err != nil {
		return err
	}
	ram.enabled = ram.enabled || ram.model != "" || ram.kernel != "" || ram.reuse
	switch {
	case ram.enabled && (serial || probe || layout || audit || *info || split != ""):
		return errors.New("RAM boot requires TCP and cannot run diagnostic boot modes")
	case ram.kernel != "" && !nucKernel(ram.kernel):
		return errors.New("--kernel " + nucKernels)
	case peer != "" && !ram.enabled:
		return errors.New("--peer requires RAM mode")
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
	if prompt != "" || ram.instructions != "" {
		// In interactive mode leave room for at least one byte of user input.
		test := prompt
		if test == "" {
			test = "x"
		}
		if _, err := qwenFrame(ram.question(test), *limit); err != nil {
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
	if ram.model != "" {
		// Explicit initial upload selects the bit-preserving 16-row kernel.
		// Reconnecting without --model leaves the existing selection alone.
		if ram.kernel == "" {
			ram.kernel = "tile"
		}
		f, size, _, err := nucOpenModel(ram.model)
		if err != nil {
			return err
		}
		f.Close()
		if err := ram.checkInitialModel(size); err != nil {
			return err
		}
	}
	if !sim {
		a, err := nucAddress(addr)
		if err != nil {
			return err
		}
		if ram.enabled {
			if peer == "" {
				peer = "10.0.2.15"
				if a.IP.IsLoopback() {
					peer = "127.0.0.1"
				}
			}
			remote, err := nucAddress(peer + ":1")
			if err != nil || !a.IP.Mask(net.CIDRMask(24, 32)).Equal(remote.IP.Mask(net.CIDRMask(24, 32))) {
				return errors.New("--peer must be a private IPv4 address on the same /24 as --addr")
			}
			ram.peer = remote.IP
		}
		server, err := net.ListenTCP("tcp4", a)
		if err != nil {
			return err
		}
		defer server.Close()
		fmt.Fprintln(status, "NUC listening on", server.Addr())
		return nucAccept(ctx, server, log, ram.talk(ctx, in, out, status, prompt, *limit, *ping, *info))
	}
	talk := ram.talk(ctx, in, out, status, prompt, *limit, *ping, *info)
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
	if ram.enabled {
		vm.config, vm.model = "ram "+vm.config, ""
	}
	if split != "" {
		vm.config = split + " " + vm.config
	}
	if audit {
		vm.config = "audit " + vm.config
	}
	return vm.run(ctx, status, log, talk)
}
