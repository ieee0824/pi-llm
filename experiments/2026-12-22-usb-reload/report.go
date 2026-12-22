package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const studyDir = "experiments/2026-12-22-usb-reload"

func median(values []int) float64 {
	x := slices.Clone(values)
	slices.Sort(x)
	return float64(x[(len(x)-1)/2]+x[len(x)/2]) / 2
}

// Summarize the Pi's generation time, never the host command duration.
// Keep the original phases and also pool the early and late trials separately.
func summarize(out io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return err
	}
	if len(records) < 2 {
		return fmt.Errorf("%s: missing data", path)
	}
	header := strings.Join(records[0], ",")
	sim := header == "mode,run,phase,tokens,us"
	if !sim && header != "run,phase,backend,start_s,end_s,tokens,us,mask,last_mask,qcalls,q_us,error,retries" {
		return fmt.Errorf("%s: unknown timing table", path)
	}
	var order []string
	groups := map[string][]int{}
	add := func(k string, us int) {
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], us)
	}
	for i, row := range records[1:] {
		var phase, backend, tokens, elapsed string
		if sim {
			backend, phase, tokens, elapsed = row[0], row[2], row[3], row[4]
		} else {
			phase, backend, tokens, elapsed = row[1], row[2], row[5], row[6]
			n, err := strconv.Atoi(tokens)
			count, mask := 0, "0"
			if backend == "auto" {
				count, mask = (5+n-1)*20+n, "3"
			}
			if err != nil || (n != 16 && n != 64) || (backend != "cpu" && backend != "auto") ||
				row[0] != strconv.Itoa(i) || row[7] != "3" || row[8] != mask || row[9] != strconv.Itoa(count) || row[11] != "0" || row[12] != "0" {
				return fmt.Errorf("%s:%d: unexpected run, length or QPU status", path, i+2)
			}
		}
		us, err := strconv.Atoi(elapsed)
		if err != nil || us <= 0 {
			return fmt.Errorf("%s:%d: invalid time", path, i+2)
		}
		key := tokens + "," + backend + ","
		add(key+phase, us)
		if strings.HasPrefix(phase, "fast_") {
			add(key+"pre60s", us)
		}
		if strings.HasPrefix(phase, "slow_") {
			add(key+"post60s", us)
		}
		if phase == "before" || phase == "after" {
			add(key+"pooled", us)
		}
	}
	for _, k := range order {
		x := groups[k]
		if _, err := fmt.Fprintf(out, "%s,%s,%d,%.1f,%d,%d\n", filepath.Base(path), k, len(x), median(x), slices.Min(x), slices.Max(x)); err != nil {
			return err
		}
	}
	return nil
}

func report(out io.Writer, paths []string) error {
	if len(paths) == 0 {
		for _, name := range []string{"sim", "late", "cold", "diagnostic", "late64", "burst16", "burst64", "demand16", "demand64"} {
			paths = append(paths, filepath.Join(studyDir, name+".csv"))
		}
	}
	fmt.Fprintln(out, "file,tokens,backend,phase,n,median_us,min_us,max_us")
	for _, p := range paths {
		if e := summarize(out, p); e != nil {
			return e
		}
	}
	return nil
}
