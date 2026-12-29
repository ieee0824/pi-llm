package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const nucAVX2Ports = "stock|gpr|direct|pipe|shuffle|fold|split|mix|split1"
const nucTriplesPorts = "zword3|zswap|zvbmi|zlocal|zpair|ztable|zgrain|znext"
const nucVNNIPorts = "yword|ybyte|zword|zbyte|zwordpf|zbytepf|" + nucTriplesPorts
const nucPorts = nucAVX2Ports + "|" + nucVNNIPorts
const nucVNNILegacy = "VNNICHECK 54 46368"
const nucVNNITriple = "VNNICHECK 63 54096"
const nucVNNIOK = "VNNICHECK 72 61824"

func nucTriples(port string) bool {
	return slices.Contains(strings.Split(nucTriplesPorts, "|"), port)
}

const nucMicroOK = "MICROCHECK 80 27440 90"

func nucValidPort(name string) bool { return slices.Contains(strings.Split(nucPorts, "|"), name) }

const nucFastAux = "plain-mix+tx+quick+decl+cores"
const nucFastDraft = "3:40:dep-80-70-70"

func (r *nucRAM) cpuDefaults() {
	if r.kernel == "" {
		r.kernel = "pi-block-guide-avx2-pool4"
	}
	if r.port == "" {
		r.port = "znext"
	}
	if r.attention == "" {
		r.attention = "soft"
	}
	if r.swiglu == "" {
		r.swiglu = "wide"
	}
	if r.draft == "" {
		r.draft = nucFastDraft
	}
}

func (r nucRAM) checkPort() error {
	if r.cpuFast && (r.sim || r.fourGroups != 0 || r.kernel != "pi-block-guide-avx2-pool4" ||
		r.port != "znext" || r.attention != "soft" || r.swiglu != "wide" || r.draft != nucFastDraft ||
		(r.residentCRC != "" && r.residentCRC != "1ef377ed")) {
		return errors.New("--cpu-fast requires CPU-only QW41 3B with pool4, znext, soft, wide and --draft " + nucFastDraft)
	}
	if r.fourGroups != 0 && (!nucFourGroups(r.fourGroups) || r.residentCRC != "1ef377ed" ||
		r.kernel != "pi-block-guide-avx2-pool4" || r.port != "zswap" || r.attention != "soft" ||
		r.swiglu != "wide" || r.draft != "3:40:dep-80-70-70") {
		return errors.New("--four-groups requires the prequalified QW41 3B resident profile and a tested partition")
	}
	if crc := r.residentCRC; crc != "" {
		if r.sim || r.model != "" || r.port == "" || len(crc) != 8 || strings.Trim(crc, "0123456789abcdef") != "" {
			return errors.New("--resident-crc requires 8 lowercase hex digits, --port, --kernel and no --model")
		}
	}
	if r.swiglu != "" && (r.port == "" || !nucValidGate(r.swiglu)) {
		return errors.New("--swiglu requires --port and one of " + nucGates)
	}
	if r.attention != "" && (r.port == "" || !nucValidAttention(r.attention)) {
		return errors.New("--attention requires --port and one of " + nucAttentionModes)
	}
	if r.port == "" {
		return nil
	}
	if !nucValidPort(r.port) {
		return errors.New("--port " + nucPorts)
	}
	switch r.kernel {
	case "pi-block-avx2-mp", "pi-block-guide-avx2-mp", "pi-block-guide-avx2-pool3", "pi-block-guide-avx2-pool4":
		return nil
	}
	return errors.New("--port requires a 3B QW41 model and an explicit pi-block-avx2-mp or pi-block-guide-avx2-{mp,pool3,pool4} kernel")
}

func (l *nucLink) setPort(name string) error {
	if !nucValidPort(name) {
		return fmt.Errorf("%w: /port %s", errNucRAM, nucPorts)
	}
	s := "PORT " + name
	if err := l.send(s + "\n"); err != nil {
		return err
	}
	msg, err := l.read()
	if err != nil {
		return err
	}
	if strings.HasPrefix(msg, "ERROR ") {
		return fmt.Errorf("%w: /port %.100q", errNucRAM, saraTerminal(msg))
	}
	if msg != s {
		return fmt.Errorf("invalid PORT reply %.100q", msg)
	}
	l.previous = nil
	return nil
}

func nucNumbers(fields []string, dst []uint64) error {
	if len(fields) != len(dst) {
		return errors.New("invalid counter count")
	}
	for i, field := range fields {
		n, err := strconv.ParseUint(field, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != field {
			return errors.New("invalid counter")
		}
		dst[i] = n
	}
	return nil
}

// A zero save mask distinguishes a preflight refusal from a restore or
// arithmetic error. Never send register data over the diagnostic protocol.
func (l *nucLink) vectorState(status io.Writer) ([8]uint64, error) {
	var v [8]uint64
	if err := l.send("VSTATE\n"); err != nil {
		return v, err
	}
	s, err := l.read()
	if err != nil {
		return v, err
	}
	fields := strings.Split(s, " ")
	invalid := fmt.Errorf("%w: invalid VSTATE reply %.150q", errNucRAM, saraTerminal(s))
	if fields[0] != "VSTATE" || nucNumbers(fields[1:], v[:]) != nil ||
		v[0] > 1 || v[1]&^12 != 0 || v[2] > 1 || v[3] > 1 || v[5]>>32 != 0 ||
		(v[0] == 0) != (v[5] == 0) || v[0] == 1 && v[5]&7 != 7 {
		return v, invalid
	}
	mask, size := v[6], v[7]
	if mask == 0 {
		if size != 0 {
			return v, invalid
		}
	} else if v[0] != 1 || v[1] != 0 || v[2] != 1 || v[4]&1 == 0 ||
		(v[4]|7)&^v[5] != 0 ||
		!(mask == 4 && size == 832 && v[4]&224 == 0 || mask == 228 && size == 2688 && v[4]&231 == 231) {
		return v, invalid
	}
	fmt.Fprintf(status, "NUC state hw=%d ts_em=%d osfxsr=%d osxsave=%d xcr0=%#x supported=%#x mask=%#x bytes=%d\n",
		v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7])
	return v, nil
}

func (l *nucLink) portStats() (string, [4]uint64, error) {
	var counts [4]uint64
	if err := l.send("PORTSTATS\n"); err != nil {
		return "", counts, err
	}
	msg, err := l.read()
	if err != nil {
		return "", counts, err
	}
	fields := strings.Split(msg, " ")
	invalid := fmt.Errorf("%w: invalid PORTS reply %.100q", errNucRAM, saraTerminal(msg))
	if len(fields) < 2 || fields[0] != "PORTS" || !nucValidPort(fields[1]) {
		return "", counts, invalid
	}
	if nucTriples(fields[1]) {
		if nucNumbers(fields[2:], counts[:]) != nil {
			return "", counts, invalid
		}
	} else {
		// Original kernels count three positions as a double plus a single.
		var old [3]uint64
		if nucNumbers(fields[2:], old[:]) != nil {
			return "", counts, invalid
		}
		counts = [4]uint64{old[0], old[1], 0, old[2]}
	}
	return fields[1], counts, nil
}

func (l *nucLink) micro(arg string, status io.Writer) error {
	f := strings.Split(arg, " ")
	if len(f) != 3 || (!nucValidPort(f[0]) && f[0] != "expanded") ||
		(f[1] != "1" && f[1] != "2" && f[1] != "4" && !(f[1] == "3" && (nucTriples(f[0]) || f[0] == "zwordpf"))) ||
		(f[2] != "hot" && f[2] != "mid" && f[2] != "stream") {
		return fmt.Errorf("%w: /micro %s|expanded 1|2|4 hot|mid|stream (also 3 for zwordpf|%s)", errNucRAM, nucPorts, nucTriplesPorts)
	}
	request := "MICRO " + arg
	if err := l.send(request + "\n"); err != nil {
		return err
	}
	reply, err := l.read()
	if err != nil {
		return err
	}
	suffix, ok := strings.CutPrefix(reply, request+" ")
	var result [3]uint64
	panels := map[string]uint64{"hot": 2048, "mid": 8192, "stream": 131072}[f[2]]
	if f[2] == "hot" && strings.HasPrefix(f[0], "z") {
		panels *= 2
	}
	guards := map[string]uint64{"hot": 33, "mid": 6, "stream": 128}[f[2]]
	if !ok || nucNumbers(strings.Split(suffix, " "), result[:]) != nil || result[0] == 0 || result[1] != panels || result[2] != guards {
		return fmt.Errorf("%w: invalid MICRO reply %.100q", errNucRAM, saraTerminal(reply))
	}
	fmt.Fprintf(status, "NUC micro %s ticks=%d panels=%d restores=%d\n", arg, result[0], panels, guards)
	return nil
}

// The APIC IDs and work sizes are assigned by the firmware. Never infer
// a sibling relationship from adjacent logical processor numbers.
func (l *nucLink) topology(status io.Writer) ([4]uint64, error) {
	var ids [4]uint64
	if err := l.send("TOPO\n"); err != nil {
		return ids, err
	}
	s, err := l.read()
	if err != nil {
		return ids, err
	}
	f := strings.Split(s, " ")
	invalid := fmt.Errorf("%w: invalid CPU topology %.160q", errNucRAM, saraTerminal(s))
	if len(f) != 5 || f[0] != "TOPO" {
		return ids, invalid
	}
	var cores [4][3]uint64
	for i, v := range f[1:] {
		if nucNumbers(strings.Split(v, ":"), cores[i][:]) != nil {
			return ids, invalid
		}
		id := cores[i][0]
		if id > 255 || slices.Contains(ids[:i], id) {
			return ids, invalid
		}
		ids[i] = id
	}
	if cores[0][1] != cores[3][1] || cores[1][1] != cores[2][1] || cores[0][1] == cores[1][1] ||
		cores[0][2] == cores[3][2] || cores[1][2] == cores[2][2] {
		return ids, invalid
	}
	fmt.Fprintln(status, "NUC", s)
	return ids, nil
}

func (l *nucLink) contend(arg string, status io.Writer) error {
	f := strings.Split(arg, " ")
	choices := map[string][]int{"solo": {1}, "same": {1, 2}, "apart": {1, 3}, "all": {1, 2, 3}}
	if len(f) != 3 || (!slices.Contains(strings.Split(nucAVX2Ports, "|"), f[0]) && f[0] != "read") || (f[1] != "hot" && f[1] != "stream") || choices[f[2]] == nil {
		return fmt.Errorf("%w: /contend %s|read hot|stream solo|same|apart|all", errNucRAM, nucAVX2Ports)
	}
	ids, err := l.topology(io.Discard)
	if err != nil {
		return err
	}
	request := "CONTEND " + arg
	if err := l.send(request + "\n"); err != nil {
		return err
	}
	reply, err := l.read()
	if err != nil {
		return err
	}
	expected := "16384"
	if f[1] == "stream" {
		expected = "131072"
	}
	suffix, ok := strings.CutPrefix(reply, request+" "+expected+" ")
	values := strings.Split(suffix, " ")
	lanes := choices[f[2]]
	invalid := fmt.Errorf("%w: invalid contention run %.210q", errNucRAM, saraTerminal(reply))
	if !ok || len(values) != len(lanes) {
		return invalid
	}
	last, first := uint64(0), ^uint64(0)
	for i, field := range values {
		var a [4]uint64
		if nucNumbers(strings.Split(field, ":"), a[:]) != nil || a[0] != ids[lanes[i]] || a[1] == 0 ||
			a[2] >= a[3] || a[1] > a[3]-a[2] {
			return invalid
		}
		last = max(last, a[2])
		first = min(first, a[3])
	}
	if last >= first {
		return invalid
	}
	fmt.Fprintln(status, "NUC", reply)
	return nil
}
