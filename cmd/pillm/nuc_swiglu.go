package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

const nucGates = "ref|sse|wide|check-sse|check-wide"

func nucValidGate(name string) bool { return slices.Contains(strings.Split(nucGates, "|"), name) }

func (l *nucLink) setGate(name string) error {
	if !nucValidGate(name) {
		return fmt.Errorf("%w: /swiglu %s", errNucRAM, nucGates)
	}
	wire := "SWIGLU " + name
	if err := l.exchange(wire, wire); err != nil {
		return fmt.Errorf("%w: /swiglu %w", errNucRAM, err)
	}
	l.previous = nil
	return nil
}

func (l *nucLink) gateStats() (string, [4]uint64, error) {
	var counters [4]uint64
	if err := l.send("GLUSTATS\n"); err != nil {
		return "", counters, err
	}
	reply, err := l.read()
	if err != nil {
		return "", counters, err
	}
	bad := func() (string, [4]uint64, error) {
		return "", counters, fmt.Errorf("%w: invalid GLUSTATS reply %.140q", errNucRAM, saraTerminal(reply))
	}
	fields := strings.Split(reply, " ")
	if len(fields) != 6 || fields[0] != "GLUSTATS" || !nucValidGate(fields[1]) || nucNumbers(fields[2:], counters[:]) != nil {
		return bad()
	}
	mode := fields[1]
	base := strings.TrimPrefix(mode, "check-")
	rows, saves, checked, failed := counters[0], counters[1], counters[2], counters[3]
	if rows > 4096*4*36 || rows%36 != 0 || base == "ref" && rows != 0 || failed != 0 {
		return bad()
	}
	var wantSaves, wantChecked uint64
	if base == "wide" {
		wantSaves = rows
	}
	if mode != base {
		wantChecked = 11008 * rows
	}
	if saves != wantSaves || checked != wantChecked {
		return bad()
	}
	return mode, counters, nil
}

func (l *nucLink) gateMicro(mode string, status io.Writer) error {
	if !nucValidGate(mode) || strings.HasPrefix(mode, "check-") {
		return fmt.Errorf("%w: /glumicro ref|sse|wide", errNucRAM)
	}
	command := "GLUMICRO " + mode
	if err := l.send(command + "\n"); err != nil {
		return err
	}
	reply, err := l.read()
	if err != nil {
		return err
	}
	tail, ok := strings.CutPrefix(reply, command+" ")
	var result [4]uint64
	var saves uint64
	if mode == "wide" {
		saves = 37
	}
	if !ok || nucNumbers(strings.Split(tail, " "), result[:]) != nil || result[0] != 36 || result[1] == 0 || result[2] != 407296 || result[3] != saves {
		return fmt.Errorf("%w: invalid GLUMICRO reply %.140q", errNucRAM, saraTerminal(reply))
	}
	fmt.Fprintln(status, "NUC", reply)
	return nil
}
