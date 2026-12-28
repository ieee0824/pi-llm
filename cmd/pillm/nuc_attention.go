package main

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const nucAttentionModes = "ref|sse|zmm|soft|check-sse|check-zmm|check-soft"

func nucValidAttention(name string) bool {
	return slices.Contains(strings.Split(nucAttentionModes, "|"), name)
}

func (l *nucLink) setAttention(name string) error {
	if !nucValidAttention(name) {
		return fmt.Errorf("%w: /attention %s", errNucRAM, nucAttentionModes)
	}
	wire := "ATTENTION " + name
	if err := l.exchange(wire, wire); err != nil {
		return fmt.Errorf("%w: /attention %w", errNucRAM, err)
	}
	l.previous = nil
	return nil
}

// The counters describe one request. One group has eight heads of 128
// elements. A wide group must restore its register state once.
func (l *nucLink) attentionStats() (string, [5]uint64, error) {
	var n [5]uint64
	if err := l.send("ATTNSTATS\n"); err != nil {
		return "", n, err
	}
	reply, err := l.read()
	if err != nil {
		return "", n, err
	}
	f := strings.Split(reply, " ")
	invalid := func() (string, [5]uint64, error) {
		return "", n, fmt.Errorf("%w: invalid ATTNSTATS reply %.150q", errNucRAM, saraTerminal(reply))
	}
	if len(f) != 7 || f[0] != "ATTNSTATS" || !nucValidAttention(f[1]) || nucNumbers(f[2:], n[:]) != nil {
		return invalid()
	}
	groups, keys, restored, checked, failed := n[0], n[1], n[2], n[3], n[4]
	base := strings.TrimPrefix(f[1], "check-")
	if failed != 0 || groups > 4096*4*72 || groups%72 != 0 || keys < groups || keys > 4096*groups || base == "ref" && groups != 0 {
		return invalid()
	}
	var wantRestored, wantChecked uint64
	if base == "zmm" || base == "soft" {
		wantRestored = groups
	}
	if base != f[1] {
		wantChecked = groups * 1024
	}
	if checked != wantChecked || restored != wantRestored {
		return invalid()
	}
	return f[1], n, nil
}

func (l *nucLink) attentionMicro(args string, status io.Writer) error {
	mode, size, ok := strings.Cut(args, " ")
	n, err := strconv.Atoi(size)
	if !ok || !nucValidAttention(mode) || strings.HasPrefix(mode, "check-") || err != nil || n < 1 || n > 4096 || strconv.Itoa(n) != size {
		return fmt.Errorf("%w: /attnmicro ref|sse|zmm|soft KEYS (1..4096)", errNucRAM)
	}
	wire := "ATTNMICRO " + args
	if err := l.send(wire + "\n"); err != nil {
		return err
	}
	reply, err := l.read()
	if err != nil {
		return err
	}
	tail, ok := strings.CutPrefix(reply, wire+" ")
	var counts [4]uint64
	reps := uint64((8191 + n) / n)
	var restored uint64
	if mode == "zmm" || mode == "soft" {
		restored = reps + 1
	}
	if !ok || nucNumbers(strings.Split(tail, " "), counts[:]) != nil ||
		counts[0] != reps || counts[1] == 0 || counts[2] != uint64(2*(1024+8*n)) || counts[3] != restored {
		return fmt.Errorf("%w: invalid ATTNMICRO reply %.150q", errNucRAM, saraTerminal(reply))
	}
	fmt.Fprintln(status, "NUC", reply)
	return nil
}
