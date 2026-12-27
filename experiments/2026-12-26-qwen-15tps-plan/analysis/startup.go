//go:build ignore

// Count the firmware's two disjoint timed setup regions exactly once per
// boot. These exclude time spent sending the image and other USB checks.
package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

const gpuCheck = "GPUとCPUの計算結果を照合中\n"

func checkedTrace(path string) string {
	raw := readFile(path)
	if filepath.Base(path) != "warm.log" || !strings.HasPrefix(raw, gpuCheck) {
		return raw
	}
	return afterCheck(raw, path)
}

func afterCheck(raw, where string) string {
	line, trace, ok := strings.Cut(strings.TrimPrefix(raw, gpuCheck), "\n")
	field, prefix := strings.CutPrefix(line, "Qwen GPU照合 13472点、最大誤差 |差|/(1+|参照|) = ")
	worst, err := strconv.ParseFloat(field, 64)
	check(ok && strings.HasPrefix(raw, gpuCheck) && prefix && err == nil && worst >= 0 && worst <= .0002, "bad warm-up check %s", where)
	return trace
}

// Final measurements always reload the image, even if it hasn't changed.
// This is a Mac-side interval and overlaps firmware timers. Never add it to
// the two non-overlapping intervals used for the break-even calculation.
func bootTime(raw, crc, where string) int {
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	n := len(lines)
	check(n >= 5 && lines[n-2] == "RAM ready" && strings.HasPrefix(lines[n-1], "update_total_us="), "missing RAM boot %s", where)
	bytes, sends, reused, finalStatus := 0, 0, 0, false
	for _, line := range lines[:n-2] {
		switch {
		case strings.HasPrefix(line, "kernel bytes="):
			check(bytes == 0 && strings.HasSuffix(line, " resume=0"), "resumed kernel %s", where)
			bytes = number(strings.TrimSuffix(strings.TrimPrefix(line, "kernel bytes="), " resume=0"))
			check(bytes > 0, "empty image %s", where)
		case bytes > 0 && strings.HasPrefix(line, fmt.Sprintf("kernel %d/%d 100.00%% ", bytes, bytes)):
			check(strings.HasSuffix(line, fmt.Sprintf(" sent=%d reused=0", bytes)), "partial kernel %s", where)
			sends++
		case line == "model reused, 0 bytes sent":
			reused++
		case strings.HasPrefix(line, "source="):
			finalStatus = strings.HasPrefix(line, "source=ram image_crc="+crc+" model_bytes=309012032 model_crc=be34a60c valid=true phase=idle ")
		}
	}
	us := number(strings.TrimPrefix(lines[n-1], "update_total_us="))
	check(sends == 1 && reused == 1 && finalStatus && us > 0, "wrong reload %s", where)
	return us
}

type sessionCost struct {
	boots, answers                 int
	load, index, responses, update int
}

func startupCost(rows []sample) sessionCost {
	seen := make(map[string][3]int)
	var sum sessionCost
	for _, r := range rows {
		t := [3]int{r.s["load_us"], r.s["search_build_us"], r.s["boot_update_us"]}
		check(r.block != "" && t[0] > 0 && t[1] > 0 && r.s["total_us"] > 0, "incomplete startup times for %s", r.block)
		if prev, ok := seen[r.block]; ok {
			check(prev == t, "boot times changed in %s", r.block)
		} else {
			seen[r.block] = t
			sum.boots++
			sum.load += t[0]
			sum.index += t[1]
			sum.update += t[2]
		}
		sum.answers++
		sum.responses += r.s["total_us"]
	}
	return sum
}

func (a sessionCost) recoveredAt(b sessionCost) string {
	check(a.answers > 0 && a.answers == b.answers && a.boots > 0 && a.boots == b.boots, "unequal workloads")
	// Compare averages as integer ratios. Avoid rounding an exact crossing
	// into the following request. NA means no positive steady-state saving.
	n := int64((b.load+b.index)-(a.load+a.index)) * int64(a.answers)
	d := int64(a.responses-b.responses) * int64(a.boots)
	if d <= 0 {
		return "NA"
	}
	if n <= 0 {
		return "0"
	}
	return strconv.FormatInt((n+d-1)/d, 10)
}

func startupReport(rows []sample) {
	name := checkTrial(rows)
	fmt.Println("opt\tpass\tboots_per_variant\tanswers_per_variant\told_load_s\tnew_load_s\told_index_s\tnew_index_s\textra_s_per_boot\tsaved_s_per_answer\tbreak_even_answers\told_update_s\tnew_update_s")
	for _, opt := range []string{"A", "D"} {
		for pass := 0; pass <= 4; pass++ {
			a := startupCost(selectRows(rows, "old", opt, pass, 0))
			b := startupCost(selectRows(rows, name, opt, pass, 0))
			want := 1
			if pass == 0 {
				want = 4
			}
			check(a.boots == want && b.boots == want, "unexpected number of boots")
			check(a.answers == 12*want && b.answers == 12*want, "missing answers per boot")
			s := float64(a.boots) * 1e6
			check(a.update > 0 && b.update > 0, "no host update interval")
			fmt.Printf("%s\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%s\t%.6f\t%.6f\n",
				opt, pass, a.boots, a.answers, float64(a.load)/s, float64(b.load)/s, float64(a.index)/s, float64(b.index)/s,
				float64((b.load+b.index)-(a.load+a.index))/s, float64(a.responses-b.responses)/(float64(a.answers)*1e6), a.recoveredAt(b), float64(a.update)/s, float64(b.update)/s)
		}
	}
}
