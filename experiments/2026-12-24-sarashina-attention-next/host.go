package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// A host sample is an observation during a request, not a timestamp of
// its start or finish. Never charge an interval crossing a trial boundary
// to either trial. The process can use more than one CPU.
type observation struct {
	wall, cpu float64
}

func seconds(s string) float64 {
	d, err := strconv.ParseFloat(s, 64)
	require(err == nil && d >= 0 && !math.IsInf(d, 0), "bad elapsed time %q", s)
	return d
}

func cpuSeconds(s string) float64 {
	p := strings.Split(s, ":")
	require(len(p) == 2 || len(p) == 3, "bad ps time %q", s)
	m, sec := integer(p[len(p)-2]), seconds(p[len(p)-1])
	require(sec < 60, "bad ps seconds")
	if len(p) == 3 {
		require(m < 60, "bad ps minutes")
		m += 60 * integer(p[0])
	}
	return float64(m)*60 + sec
}

func hostSamples(data []byte, trials []trial) map[string][]observation {
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require(len(lines) > 1 && lines[0] == "seconds cpu tag", "missing host samples")
	byTag := make(map[string][]observation)
	var prev observation
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		require(len(f) == 3, "bad host sample %q", l)
		for len(trials) > 0 && trials[0].tag != f[2] {
			trials = trials[1:]
		}
		require(len(trials) > 0, "out of order/unknown tag %s", f[2])
		p := observation{seconds(f[0]), cpuSeconds(f[1])}
		require(p.wall > prev.wall && p.cpu >= prev.cpu, "clock went backwards at %s", l)
		byTag[f[2]] = append(byTag[f[2]], p)
		prev = p
	}
	return byTag
}

func reportHost(log, path string) {
	r, lines := readLog(log)
	require(!r.board && !r.virtual && r.mode == "full", "requires a wall-clock QEMU run")
	trials := readTrials(r, lines)
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	samples := hostSamples(data, trials)
	var ratios []float64
	var cpu, wall float64
	fmt.Println("trial samples observed_s cpu_s core_equivalent largest_interval_s")
	for _, t := range trials {
		p := samples[t.tag]
		if len(p) < 2 {
			fmt.Printf("%s %d - - - -\n", t.tag, len(p))
			continue
		}
		var gap float64
		for i := 1; i < len(p); i++ {
			gap = max(gap, p[i].wall-p[i-1].wall)
		}
		end := p[len(p)-1]
		ds, dc := end.wall-p[0].wall, end.cpu-p[0].cpu
		fmt.Printf("%s %d %.3f %.3f %.4f %.3f\n", t.tag, len(p), ds, dc, dc/ds, gap)
		if strings.HasPrefix(t.tag, "pair") {
			ratios = append(ratios, dc/ds)
			wall += ds
			cpu += dc
		}
	}
	if len(ratios) > 0 {
		fmt.Printf("matched trials=%d observed_s=%.3f cpu_s=%.3f equivalent=%.4f range=%.4f..%.4f\n",
			len(ratios), wall, cpu, cpu/wall, slices.Min(ratios), slices.Max(ratios))
	}
}
