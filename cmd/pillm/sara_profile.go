package main

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// All durations are microseconds on the same Pi system timer. gpu_* are
// elapsed intervals, not additive durations on top of CPU work.
type saraProfile map[string]uint64

func saraNumbers(fields []string) (saraProfile, error) {
	values := saraProfile{}
	for _, kv := range fields {
		k, v, ok := strings.Cut(kv, "=")
		value, e := strconv.ParseUint(v, 10, 64)
		if _, dup := values[k]; !ok || e != nil || dup || k == "" {
			return nil, fmt.Errorf("bad measurement %q", kv)
		}
		values[k] = value
	}
	return values, nil
}

func parseSaraProfile(fields []string, mode string, index, inputs int) (saraProfile, error) {
	if len(fields) < 3 || fields[0] != "PROFILE" || fields[1] != mode || fields[2] != strconv.Itoa(index) || inputs < 4 {
		return nil, fmt.Errorf("wrong profile for %s/%d", mode, index)
	}
	p, e := saraNumbers(fields[3:])
	if e != nil {
		return nil, e
	}
	for _, key := range strings.Fields("frames unpack embed cpu prep wait collect gpu_lo gpu_hi overlap_lo overlap_hi calls ahead v3d") {
		if _, ok := p[key]; !ok {
			return nil, fmt.Errorf("missing profile field %s", key)
		}
	}
	batches := uint64(1)
	if index == 1 {
		batches = uint64((inputs + 15) / 16)
	}
	frames := batches*240 + 25
	if p["frames"] != frames || p["embed"] > p["unpack"] || p["unpack"] == 0 {
		return nil, fmt.Errorf("invalid frame count or unpack time")
	}
	if strings.Contains("BCE", mode) {
		if p["calls"] != frames || p["cpu"] != 0 || p["prep"] == 0 || p["gpu_hi"] == 0 || p["gpu_lo"] > p["gpu_hi"] ||
			p["overlap_lo"] > p["overlap_hi"] || p["overlap_hi"] > p["gpu_hi"] || p["overlap_hi"] > p["unpack"]+frames*100 ||
			p["v3d"] == 0 || p["v3d"] == 0xffffffff {
			return nil, fmt.Errorf("invalid GPU accounting %v", p)
		}
		if mode == "B" {
			if p["ahead"] != 0 || p["overlap_hi"] != 0 {
				return nil, fmt.Errorf("overlap in serial mode")
			}
		} else if p["ahead"] != frames-batches {
			return nil, fmt.Errorf("unexpected prefetch count %v", p)
		}
	} else {
		if p["cpu"] == 0 {
			return nil, fmt.Errorf("missing CPU time")
		}
		for _, k := range strings.Fields("prep wait collect gpu_lo gpu_hi overlap_lo overlap_hi calls ahead") {
			if p[k] != 0 {
				return nil, fmt.Errorf("GPU work in CPU mode: %s", k)
			}
		}
	}
	return p, nil
}

func (d *device) saraStatus(w io.Writer) error {
	reply, err := d.exchange("!")
	if err != nil {
		return err
	}
	return d.saraWait(reply, w)
}

func (d *device) saraDiagnostic(audit bool, w io.Writer) error {
	command := ":T\n"
	if audit {
		command = ":R\n"
	}
	if _, e := io.WriteString(d, command); e != nil {
		return e
	}
	var checks, tiles int
	var passed bool
	var bad string
	for i := 0; i < 512; i++ {
		data, e := d.reader.ReadSlice('\n')
		if e != nil {
			return e
		}
		line := strings.TrimSpace(string(data))
		fmt.Fprintln(w, line)
		if i == 0 {
			if line != "pi-llm / sarashina2.2 290MB" {
				return fmt.Errorf("unexpected test header %q", line)
			}
			continue
		}
		fs := strings.Fields(line)
		if len(fs) == 0 {
			return fmt.Errorf("empty test line")
		}
		switch fs[0] {
		case "CHECK":
			p, err := saraNumbers(fs[1:])
			if audit || err != nil || passed || p["gpu_us"] == 0 || p["m"] == 0 {
				return fmt.Errorf("bad QPU check %q", line)
			}
			checks++
		case "PASS":
			p, err := saraNumbers(fs[1:])
			if audit || err != nil || passed || checks == 0 || p["cases"] != uint64(checks) || p["values"] == 0 || p["max_norm_e9"] > 1000000 || p["v3d"] == 0 {
				return fmt.Errorf("bad check result %q", line)
			}
			passed = true
		case "AUDIT":
			tiles = min(tiles+16, 339)
			if !audit || passed || line != fmt.Sprintf("AUDIT %d 339", tiles) {
				return fmt.Errorf("bad CRC test %q", line)
			}
			passed = tiles == 339
		case "FAULT", "MISMATCH", "ERROR":
			bad += line + " "
		case "[done]":
			if bad != "" {
				return fmt.Errorf("Sarashina test: %s", strings.TrimSpace(bad))
			}
			if !passed {
				return fmt.Errorf("incomplete Sarashina test")
			}
			return nil
		default:
			return fmt.Errorf("unexpected test line %q", line)
		}
	}
	return fmt.Errorf("test response too long")
}

func (d *device) saraMeasured(mode, prompt string, limit, question int, w io.Writer) (saraResult, error) {
	var r saraResult
	frame, e := saraFrame(prompt, limit)
	if e != nil {
		return r, e
	}
	if err := d.saraStatus(w); err != nil {
		return r, err
	}
	fmt.Fprintf(w, "TRIAL %d %s %q\n", question, mode, prompt)
	r, e = d.saraGenerate(":"+mode+frame[1:], w, true)
	if e != nil {
		return r, e
	}
	if r.boostError != 0 || r.flags&15 != 0 {
		return r, fmt.Errorf("clock error %d or active flags 0x%x", r.boostError, r.flags)
	}
	return r, nil
}

func (d *device) saraExperiment(command, mode string, args []string, length int, w io.Writer) error {
	if mode != "" {
		_, err := d.saraMeasured(mode, args[0], length, 0, w)
		return err
	}
	if err := d.saraStatus(w); err != nil {
		return err
	}
	if command == "sara-check" || command == "sara-audit" {
		return d.saraDiagnostic(command == "sara-audit", w)
	}
	if command != "sara-compare" {
		return fmt.Errorf("unexpected mode %s", command)
	}
	if err := d.saraDiagnostic(true, w); err != nil {
		return err
	}
	if err := d.saraDiagnostic(false, w); err != nil {
		return err
	}
	cases := []struct{ prompt, order string }{
		{"日本の首都はどこですか。", "ABCDEF"},
		{"雪が降る季節といえば何ですか。", "EDCBAF"},
		{"富士山はどこの国にありますか。", "CDEABF"},
	}
	var different bool
	for i, tc := range cases {
		var ref saraResult
		for j, id := range tc.order {
			r, err := d.saraMeasured(string(id), tc.prompt, 6, i+1, w)
			if err != nil {
				return err
			}
			if j == 0 {
				ref = r
				continue
			}
			if !slices.Equal(r.inputs, ref.inputs) || !slices.Equal(r.ids, ref.ids) || r.text != ref.text {
				fmt.Fprintf(w, "DIFFERENT question=%d mode=%c\n", i+1, id)
				different = true
			}
		}
	}
	if different {
		return fmt.Errorf("generated IDs or text differ")
	}
	fmt.Fprintln(w, "COMPLETE trials=18")
	return nil
}
