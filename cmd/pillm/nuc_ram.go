package main

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

const nucChunk = 4 << 20

var errNucRAM = errors.New("NUC RAM")

type nucRAM struct {
	enabled, sim, reuse, timing, code                           bool
	model, kernel, instructions, draft, port, attention, swiglu string
	residentCRC                                                 string
	fourGroups                                                  int
	cpuFast                                                     bool
	peer                                                        net.IP
}

const nucKernels = "scalar|tile|fast|pi|pi-mp|pi-twin|pi-route|pi-trio|pi-wide|pi-trio-wide|pi-trio-mp|pi-byte|pi-wide-ffn|pi-byte-ffn|pi-wide-mp|pi-trio-ffn|pi-trio-wide-mp|pi-avx2-mp|pi-trio-avx2-mp" +
	"|pi-fused-avx2-mp|pi-stream-avx2-mp|pi-block-avx2-mp|pi-copy-avx2-mp|pi-block-copy-avx2-mp|pi-guide-avx2-mp|pi-block-guide-avx2-mp" +
	"|pi-block-guide-avx2-pool3|pi-block-guide-avx2-pool4"

func (r nucRAM) draftCommand() (string, error) {
	if r.draft == "" {
		return "", nil
	}
	switch r.kernel {
	case "pi-guide-avx2-mp", "pi-block-guide-avx2-mp", "pi-block-guide-avx2-pool3", "pi-block-guide-avx2-pool4":
	default:
		return "", errors.New("--draft requires an explicit guide kernel")
	}
	a, b, ok := strings.Cut(r.draft, ":")
	b, mode, custom := strings.Cut(b, ":")
	n, e1 := strconv.Atoi(a)
	p, e2 := strconv.Atoi(b)
	if !ok || e1 != nil || e2 != nil || n < 1 || n > 7 || p < 1 || p > 100 || strconv.Itoa(n) != a || strconv.Itoa(p) != b {
		return "", errors.New("--draft requires MAX:PERCENT (1..7:1..100)")
	}
	cmd := fmt.Sprintf("DRAFT %d %d", n, p)
	if custom {
		short := n == 1 && (mode == "head" || mode == "prefer" || mode == "blend" || mode == "single" && p == 100)
		if !short && !nucStepMode(n, mode) {
			return "", errors.New("use 1:PERCENT:head|prefer|blend, 1:100:single, or 2:P:dep-A-B / 3:P:dep-A-B-C (also ind)")
		}
		cmd += " " + mode
	}
	return cmd, nil
}

// The first percentage gates the extension. Subsequent percentages
// gate the actual second and third proposals. Reject trailing fields.
func nucStepMode(n int, mode string) bool {
	if n != 2 && n != 3 {
		return false
	}
	fields := strings.Split(mode, "-")
	if len(fields) != n+1 || fields[0] != "dep" && fields[0] != "ind" {
		return false
	}
	for i, s := range fields[1:] {
		value, err := strconv.Atoi(s)
		if err != nil || strconv.Itoa(value) != s || value < 0 || value > 100 || i > 0 && value == 0 {
			return false
		}
	}
	return true
}

func nucKernel(s string) bool {
	return slices.Contains(strings.Split(nucKernels, "|"), s)
}

func nucCompatible(size int64, kernel string) bool {
	p, ok := nucProfile(size)
	return ok && !(p != qwen.Coder05 && (kernel == "pi-route" || strings.HasPrefix(kernel, "pi-trio")))
}

// Reject an incompatible initial model before opening a listener or
// replacing either of the two RAM slots on the device.
func (r nucRAM) checkInitialModel(size int64) error {
	if r.port != "" && size != int64(qwen.Coder3.Size()) {
		return errors.New("--port requires QW41 Coder 3B")
	}
	if (strings.Contains(r.draft, ":dep-") || strings.Contains(r.draft, ":ind-")) && size != int64(qwen.Coder3.Size()) {
		return errors.New("multi-step --draft requires QW41 Coder 3B")
	}
	if !nucCompatible(size, r.kernel) {
		return errors.New("pi-route と pi-trio 系は0.5B専用です。1.5Bと3Bでは --kernel pi-avx2-mp または tile を指定してください")
	}
	if p, _ := nucProfile(size); r.draft != "" && p == qwen.Coder05 {
		return errors.New("--draft は1.5Bと3Bの先読み用です。0.5Bに切り替えるときは指定を外してください")
	}
	return nil
}

func (r nucRAM) start(l *nucLink, status io.Writer) error {
	if err := r.checkPort(); err != nil {
		return err
	}
	draft, err := r.draftCommand()
	if err != nil {
		return err
	}
	if r.peer != nil {
		conn, ok := l.out.(*net.TCPConn)
		if !ok || !conn.RemoteAddr().(*net.TCPAddr).IP.Equal(r.peer) {
			return fmt.Errorf("expected direct NUC peer %s", r.peer)
		}
	}
	if err := l.exchange("CAPS", "RAM 1"); err != nil {
		return fmt.Errorf("RAM boot required (make nuc-lan): %w", err)
	}
	if r.reuse {
		if err := l.exchange("REUSE", "REUSE 1"); err != nil {
			return fmt.Errorf("--reuse requires Pi-optimized NUC firmware: %w", err)
		}
		l.session = chatSession()
	}
	if r.model != "" {
		if err := l.loadModel(r.model, status); err != nil {
			return err
		}
	}
	if r.residentCRC != "" {
		// KERNEL would unconditionally prepare the 8-row layout before
		// PORT selects 16 rows again. Check the live slot on this socket,
		// then still send PORT: each new Engine starts with default settings.
		want := fmt.Sprintf("MODEL QW41 %d %s %s", qwen.Coder3.Size(), r.residentCRC, r.kernel)
		if err := l.exchange("STATUS", want); err != nil {
			return fmt.Errorf("resident model or kernel changed: %w", err)
		}
		fmt.Fprintln(status, "NUC resident kernel", r.kernel)
	} else if r.kernel != "" {
		if err := l.setKernel(r.kernel); err != nil {
			return err
		}
	}
	if r.port != "" {
		if err := l.setPort(r.port); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC port", r.port)
	}
	if r.attention != "" {
		if err := l.setAttention(r.attention); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC attention", r.attention)
	}
	if r.swiglu != "" {
		if err := l.setGate(r.swiglu); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC swiglu", r.swiglu)
	}
	if draft != "" {
		if err := l.exchange(draft, draft); err != nil {
			return fmt.Errorf("--draft requires a 1.5B or 3B model and the corresponding guide in the EFI: %w", err)
		}
	}
	if r.cpuFast {
		cmd := "AUX " + nucFastAux
		if err := l.exchange(cmd, cmd); err != nil {
			return fmt.Errorf("--cpu-fast needs the matching CPU EFI and proposal weights: %w", err)
		}
		fmt.Fprintln(status, "NUC CPU", nucFastAux)
	}
	if r.fourGroups != 0 {
		if err := l.enableFour(r.fourGroups, status); err != nil {
			return err
		}
	}
	return l.modelStatus("STATUS", status)
}

func (r nucRAM) end(l *nucLink, quit bool) error {
	if r.fourGroups != 0 || !quit && r.enabled && !r.sim {
		return l.exchange("DETACH", "DETACHED")
	}
	return l.exchange("QUIT", "BYE")
}

// Only a local command supplies the path. No bytes leave the host until
// both the protocol version and the exact length/CRC have been acknowledged.
func (l *nucLink) loadModel(path string, status io.Writer) error {
	f, size, name, err := nucOpenModel(path)
	if err != nil {
		return fmt.Errorf("%w: %v", errNucRAM, err)
	}
	defer f.Close()
	h := crc32.NewIEEE()
	if _, err := io.CopyN(h, f, size); err != nil {
		return fmt.Errorf("%w: %v", errNucRAM, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("%w: %v", errNucRAM, err)
	}
	return l.upload(f, size, name, h.Sum32(), status)
}

func (l *nucLink) ramExpect(want string) error {
	s, err := l.read()
	if err != nil {
		return err
	}
	switch s {
	case "ERROR memory", "ERROR length", "ERROR load", "ERROR checksum", "ERROR crc", "ERROR header", "ERROR numeric", "ERROR layout":
		return fmt.Errorf("%w: %s", errNucRAM, s)
	}
	if s != want {
		return fmt.Errorf("expected %q, received %.100q", want, s)
	}
	return nil
}

func (l *nucLink) upload(src io.Reader, size int64, name string, crc uint32, status io.Writer) error {
	desc := fmt.Sprintf("%d %08x", size, crc)
	l.previous = nil
	fmt.Fprintln(status, "NUC LOAD", name, desc)
	started := time.Now()
	if err := l.send("LOAD " + desc + "\n"); err != nil {
		return err
	}
	if err := l.ramExpect("SEND " + desc); err != nil {
		return err
	}
	for sent := int64(0); sent < size; {
		n := min(nucChunk, size-sent)
		if _, err := io.CopyN(l.out, src, n); err != nil {
			return fmt.Errorf("model write: %w", err)
		}
		sent += n
		if err := l.expect(fmt.Sprintf("RECEIVED %d", sent)); err != nil {
			return err
		}
		if l.trace == nil && sent%(32<<20) == 0 {
			fmt.Fprintf(status, "NUC %d / %d MiB\n", sent>>20, (size+(1<<20)-1)>>20)
		}
	}
	if err := l.ramExpect("LOADED " + name + " " + desc); err != nil {
		return err
	}
	elapsed := time.Since(started).Seconds()
	fmt.Fprintf(status, "NUC loaded %s %s in %.3f s (%.2f MiB/s)\n", name, desc, elapsed, float64(size)/(1<<20)/elapsed)
	return nil
}

func (l *nucLink) setKernel(s string) error {
	if !nucKernel(s) {
		return fmt.Errorf("%w: /kernel %s", errNucRAM, nucKernels)
	}
	if err := l.send("KERNEL " + s + "\n"); err != nil {
		return err
	}
	reply, err := l.read()
	if err != nil {
		return err
	}
	if reply == "ERROR kernel" || reply == "ERROR memory" {
		return fmt.Errorf("%w: %s (%s)", errNucRAM, reply, s)
	}
	if reply != "KERNEL "+s {
		return fmt.Errorf("invalid kernel reply %.100q", reply)
	}
	l.previous = nil
	return nil
}

func (l *nucLink) modelStatus(cmd string, status io.Writer) error {
	if err := l.send(cmd + "\n"); err != nil {
		return err
	}
	s, err := l.read()
	if err != nil {
		return err
	}
	if cmd == "SWAP" && s == "ERROR previous" {
		return fmt.Errorf("%w: 交換できる前のモデルがありません", errNucRAM)
	}
	f := strings.Split(s, " ")
	valid := cmd == "STATUS" && len(f) == 3 && f[1] == "none"
	if len(f) == 5 {
		size, err := strconv.ParseInt(f[2], 10, 64)
		_, crcErr := strconv.ParseUint(f[3], 16, 32)
		header := nucHeader(size)
		valid = err == nil && crcErr == nil && len(f[3]) == 8 && header != nil && string(header[5:9]) == f[1] && nucCompatible(size, f[4])
	}
	if !valid || f[0] != "MODEL" || !nucKernel(f[len(f)-1]) {
		return fmt.Errorf("invalid model status %.100q", s)
	}
	if cmd == "SWAP" {
		l.previous = nil
	}
	fmt.Fprintln(status, "NUC", s)
	return nil
}

func (r nucRAM) command(l *nucLink, line string, out, status io.Writer) error {
	if r.fourGroups != 0 {
		switch line {
		case "/status", "/stats", "/avx", "/pool", "/ports", "/attnstats", "/glustats", "/clock", "/vstate":
		default:
			return fmt.Errorf("%w: GPU実験中は設定とモデルを変更できません", errNucRAM)
		}
	}
	cmd, arg, _ := strings.Cut(line, " ")
	if r.cpuFast {
		switch cmd {
		case "/load", "/swap", "/port", "/kernel", "/attention", "/swiglu":
			return fmt.Errorf("%w: --cpu-fast の設定を変更するには /detach で切断してください", errNucRAM)
		}
	}
	switch cmd {
	case "/load":
		if arg != "" {
			if err := l.loadModel(arg, status); err != nil {
				return err
			}
			// A model with a different width may disable the learned 0.5B draft.
			return l.modelStatus("STATUS", status)
		}
	case "/kernel":
		start := time.Now()
		if err := l.setKernel(arg); err != nil {
			return err
		}
		fmt.Fprintf(status, "NUC kernel %s in %.6f s\n", arg, time.Since(start).Seconds())
		return nil
	case "/port":
		if err := l.setPort(arg); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC port", arg)
		return nil
	case "/ports":
		if line != cmd {
			break
		}
		mode, c, err := l.portStats()
		if err != nil {
			return err
		}
		if nucTriples(mode) {
			fmt.Fprintf(status, "NUC panels %s n1=%d n2=%d n3=%d n4=%d\n", mode, c[0], c[1], c[2], c[3])
		} else {
			fmt.Fprintf(status, "NUC panels %s n1=%d n2=%d n4=%d\n", mode, c[0], c[1], c[3])
		}
		return nil
	case "/swiglu":
		if err := l.setGate(arg); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC swiglu", arg)
		return nil
	case "/glustats":
		if line != cmd {
			break
		}
		mode, n, err := l.gateStats()
		if err != nil {
			return err
		}
		fmt.Fprintf(status, "NUC GLUSTATS %s %d %d %d %d\n", mode, n[0], n[1], n[2], n[3])
		return nil
	case "/glumicro":
		return l.gateMicro(arg, status)
	case "/attention":
		if err := l.setAttention(arg); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC attention", arg)
		return nil
	case "/attnstats":
		if line != cmd {
			break
		}
		mode, n, err := l.attentionStats()
		if err != nil {
			return err
		}
		fmt.Fprintf(status, "NUC ATTNSTATS %s %d %d %d %d %d\n", mode, n[0], n[1], n[2], n[3], n[4])
		return nil
	case "/attnmicro":
		return l.attentionMicro(arg, status)
	case "/shadow":
		if arg != "on" && arg != "off" {
			break
		}
		wire := "SHADOW " + arg
		if err := l.exchange(wire, wire); err != nil {
			return err
		}
		fmt.Fprintln(status, "NUC", wire)
		l.previous = nil
		return nil
	case "/shadowstats":
		if cmd != line {
			break
		}
		if err := l.send("SHADOWSTATS\n"); err != nil {
			return err
		}
		s, err := l.read()
		if err != nil {
			return err
		}
		f := strings.Split(s, " ")
		var count [1]uint64
		if len(f) != 2 || f[0] != "CHECKED" || nucNumbers(f[1:], count[:]) != nil {
			return fmt.Errorf("%w: invalid SHADOWSTATS reply %.150q", errNucRAM, saraTerminal(s))
		}
		fmt.Fprintln(status, "NUC", s)
		return nil
	case "/vstate":
		if line != cmd {
			break
		}
		_, err := l.vectorState(status)
		return err
	case "/clock":
		if line != cmd {
			break
		}
		if err := l.send("CLOCK\n"); err != nil {
			return err
		}
		s, err := l.read()
		if err != nil {
			return err
		}
		f := strings.Split(s, " ")
		var c [5]uint64
		if len(f) != 6 || f[0] != "CLOCK" || nucNumbers(f[1:], c[:]) != nil || slices.Contains(c[:], 0) {
			return fmt.Errorf("%w: invalid CLOCK reply %.150q", errNucRAM, saraTerminal(s))
		}
		fmt.Fprintln(status, "NUC", s)
		return nil
	case "/topo":
		if line != cmd {
			break
		}
		_, err := l.topology(status)
		return err
	case "/contend":
		return l.contend(arg, status)
	case "/vnnicheck":
		if line != cmd {
			break
		}
		if err := l.send("VNNICHECK\n"); err != nil {
			return err
		}
		reply, err := l.read()
		if err != nil {
			return err
		}
		if reply != nucVNNIOK && reply != nucVNNITriple && reply != nucVNNILegacy {
			return fmt.Errorf("%w: invalid VNNICHECK reply %.100q", errNucRAM, saraTerminal(reply))
		}
		fmt.Fprintln(status, "NUC", reply)
		return nil
	case "/microcheck":
		if line != cmd {
			break
		}
		if err := l.exchange("MICROCHECK", nucMicroOK); err != nil {
			return fmt.Errorf("microcheck: %w", err)
		}
		fmt.Fprintln(status, "NUC", nucMicroOK)
		return nil
	case "/micro":
		return l.micro(arg, status)
	case "/poolcheck":
		if line != cmd {
			break
		}
		if err := l.send("POOLCHECK\n"); err != nil {
			return err
		}
		s, err := l.read()
		if err != nil {
			return err
		}
		if s != "POOL OK" {
			return fmt.Errorf("%w: /poolcheck %.100q", errNucRAM, saraTerminal(s))
		}
		fmt.Fprintln(status, "NUC pool check OK")
		return nil
	case "/pool":
		if line != cmd {
			break
		}
		p, err := l.poolStats()
		if err != nil {
			return err
		}
		fmt.Fprintf(status, "NUC pool workers=%d ap_rows=%d,%d,%d bsp_rows=%d bsp_calls=%d overlap_jobs=%d\n", p[0], p[1], p[2], p[3], p[4], p[5], p[6])
		return nil
	case "/avx":
		if line != cmd {
			break
		}
		v, err := l.vectorStats()
		if err != nil {
			return err
		}
		fmt.Fprintf(status, "NUC AVX2 entered=%d changed=%d restored=%d skipped=%d rows=%d\n", v[0], v[1], v[2], v[3], v[4])
		return nil
	case "/stats":
		if line != cmd {
			break
		}
		if err := l.send("STATS\n"); err != nil {
			return err
		}
		msg, err := l.read()
		if err != nil {
			return err
		}
		if msg == "ERROR frame" || msg == "ERROR model" {
			return fmt.Errorf("%w: /stats にはPi移植版のEFIが必要です", errNucRAM)
		}
		f := strings.Split(msg, " ")
		if len(f) != 5 || f[0] != "STATS" {
			return fmt.Errorf("invalid statistics %.100q", msg)
		}
		var values [4]uint64
		for i, v := range f[1:] {
			u, e := strconv.ParseUint(v, 10, 32)
			if e != nil {
				return fmt.Errorf("invalid count %.100q", v)
			}
			values[i] = u
		}
		if values[1] > values[0] || values[3] > values[2] {
			return errors.New("inconsistent NUC counters")
		}
		fmt.Fprintf(status, "NUC proposed=%d accepted=%d dispatches=%d fallbacks=%d\n", values[0], values[1], values[2], values[3])
		return nil
	case "/status", "/swap":
		if line == cmd {
			return l.modelStatus(strings.ToUpper(cmd[1:]), status)
		}
	case "/info":
		if line == cmd {
			return l.inventory(out)
		}
	}
	return fmt.Errorf("%w: /load PATH, /status, /swap, /kernel %s, /stats, /avx, /poolcheck, /pool, /port NAME, /ports, /attention NAME, /attnstats, /attnmicro NAME KEYS, /swiglu NAME, /glustats, /glumicro NAME, /shadow on|off, /shadowstats, /microcheck, /vnnicheck, /micro NAME N SIZE, /topo, /clock, /vstate, /contend NAME SIZE GROUP, /ask JSON, /info, /detach, /quit", errNucRAM, nucKernels)
}

// Counts are per AVX2 entry, including bounded BSP slices in pool4.
// STATS still counts matrix jobs.
func (l *nucLink) vectorStats() ([5]uint64, error) {
	var values [5]uint64
	if err := l.send("VSTATS\n"); err != nil {
		return values, err
	}
	msg, err := l.read()
	if err != nil {
		return values, err
	}
	if msg == "ERROR frame" || msg == "ERROR model" {
		return values, fmt.Errorf("%w: /avx にはAVX2版のEFIが必要です", errNucRAM)
	}
	f := strings.Split(msg, " ")
	if len(f) != 6 || f[0] != "AVX2" {
		return values, fmt.Errorf("invalid vector statistics %.100q", msg)
	}
	for i, s := range f[1:] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return values, fmt.Errorf("invalid vector counter %.100q", s)
		}
		values[i] = n
	}
	if values[1] > values[0] || values[2] != values[0] || (values[0] == 0 && values[4] != 0) {
		return values, errors.New("inconsistent or unrestored AVX2 state")
	}
	return values, nil
}

func (l *nucLink) poolStats() ([7]uint64, error) {
	var p [7]uint64
	if err := l.send("PSTATS\n"); err != nil {
		return p, err
	}
	s, err := l.read()
	if err != nil {
		return p, err
	}
	f := strings.Split(s, " ")
	if len(f) != len(p)+1 || f[0] != "POOL" {
		return p, fmt.Errorf("%w: invalid pool statistics %.100q", errNucRAM, saraTerminal(s))
	}
	for i, v := range f[1:] {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != v {
			return p, errors.New("invalid pool counter")
		}
		p[i] = n
	}
	if p == [7]uint64{} {
		return p, nil // Last request did not use a pool.
	}
	if (p[0] != 3 && p[0] != 4) || p[1] == 0 || p[2] == 0 || p[3] == 0 ||
		(p[0] == 4) != (p[4] > 0) || (p[0] == 4) != (p[5] > 0) {
		return p, errors.New("inconsistent pool participation")
	}
	return p, nil
}
