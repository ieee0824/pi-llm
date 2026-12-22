package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// These diagnostics only exist on the matching RAM research builds.
func (d *device) devStride(w io.Writer, pad string) error {
	if _, err := io.WriteString(d, ":stride "+pad+"\n"); err != nil {
		return err
	}
	want := 180
	if pad != "0" {
		want = 60
	}
	var count, values uint64
	var passed bool
	for i := 0; i < want+3; i++ {
		b, err := d.reader.ReadSlice('\n')
		if err != nil {
			return err
		}
		line := strings.TrimSpace(string(b))
		fmt.Fprintln(w, line)
		if i == 0 && saraBanner(line) {
			continue
		}
		if line == "[done]" && passed {
			return nil
		}
		name, fields, ok := strings.Cut(line, " ")
		if !ok || i == 0 || passed {
			return fmt.Errorf("unexpected stride line %q", line)
		}
		p, err := saraNumbers(strings.Fields(fields))
		if err != nil {
			return fmt.Errorf("invalid stride response %q: %w", line, err)
		}
		switch name {
		case "STRIDE":
			if p["k"] != 4096 || p["m"] == 0 || p["n"] == 0 || p["gpu_us"] == 0 || p["lo_us"] > p["gpu_us"] || p["repeat"] < 1 || p["repeat"] > 5 {
				return fmt.Errorf("bad stride measurement %q", line)
			}
			count++
			values += p["m"] * p["n"]
		case "PASS":
			passed = count == uint64(want) && p["cases"] == count && p["values"] == values && strconv.FormatUint(p["pad"], 10) == pad && p["v3d"] > 0 && p["v3d"] < 0xffffffff
			if !passed {
				return fmt.Errorf("invalid stride summary %q", line)
			}
		default:
			return fmt.Errorf("unexpected stride response %q", line)
		}
	}
	return fmt.Errorf("stride test did not finish")
}

func (d *device) devRANS(w io.Writer, method string, virtual bool) error {
	if _, err := io.WriteString(d, ":rans "+method+"\n"); err != nil {
		return err
	}
	var rows uint64
	var passed, clock bool
	audit := method == "audit"
	want := uint64(120)
	if method == "0" {
		want = 160
	}
	for i := 0; i < 192; i++ {
		b, err := d.reader.ReadSlice('\n')
		if err != nil {
			return err
		}
		line := strings.TrimSpace(string(b))
		fmt.Fprintln(w, line)
		if i == 0 && saraBanner(line) {
			continue
		}
		if line == "[done]" && clock {
			return nil
		}
		name, fields, ok := strings.Cut(line, " ")
		if !ok || i == 0 || clock || passed && name != "CLOCK" {
			return fmt.Errorf("unexpected rANS line %q", line)
		}
		p, err := saraNumbers(strings.Fields(fields))
		if err != nil {
			return fmt.Errorf("invalid rANS response %q: %w", line, err)
		}
		switch name {
		case "RANS-AUDIT":
			if !audit || rows >= 44 || p["method"] != rows/11 || p["frames"] != min(uint64(339), 32*(1+rows%11)) || (rows%11 == 10 && p["wide"] != 24) {
				return fmt.Errorf("invalid CRC progress %q", line)
			}
			rows++
		case "RANS":
			if audit || p["frame"] >= 339 || p["method"] > 3 || p["repeat"] < 1 || p["repeat"] > 5 || p["unpack_us"] == 0 || p["symbols"] == 0 {
				return fmt.Errorf("invalid rANS trial %q", line)
			}
			rows++
		case "PASS":
			if audit {
				passed = rows == 44 && p["frames"] == 339 && p["methods"] == 4 && p["wide"] == 24
			} else {
				passed = rows == want && p["cases"] == want && strconv.FormatUint(p["candidate"], 10) == method
			}
			if !passed {
				return fmt.Errorf("invalid rANS summary %q", line)
			}
		case "CLOCK":
			if !passed || (!virtual && (p["run_arm"] != 1000000000 || p["end_arm"] != 1000000000 || p["boost_error"] != 0 || p["flags"]&15 != 0)) {
				return fmt.Errorf("rANS clocks %q", line)
			}
			clock = true
		default:
			return fmt.Errorf("unexpected rANS response %q", line)
		}
	}
	return fmt.Errorf("rANS test incomplete")
}
