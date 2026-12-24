package main

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// The sampler has integer wall seconds and cumulative process CPU time.
// A ratio of one means one equivalent core, not 100% of the Mac. Neither
// the instantaneous process count nor load average tells us which core ran.
type hostSample struct {
	wall       int64
	cpu, load  float64
	count      int64
	tag        string
	pos, layer int64
}

func positive(s string) float64 {
	x, err := strconv.ParseFloat(s, 64)
	check(err == nil && x >= 0 && !math.IsInf(x, 0), "invalid number %q", s)
	return x
}

func cpuSeconds(s string) float64 {
	p := strings.Split(s, ":")
	check(len(p) == 2 || len(p) == 3, "bad process time %q", s)
	seconds := positive(p[len(p)-1])
	check(seconds < 60, "bad seconds %q", s)
	minutes := number(p[len(p)-2])
	check(minutes >= 0, "negative CPU duration %q", s)
	if len(p) == 3 {
		hours := number(p[0])
		check(hours >= 0 && minutes < 60, "bad process time %q", s)
		minutes += hours * 60
	}
	return float64(minutes)*60 + seconds
}

func loadSamples(path string) []hostSample {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var samples []hostSample
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		// Before the first response the serial stream may not yet
		// contain a layer marker, so do not infer any progress.
		check(len(f) == 9 || len(f) == 7 || len(f) == 6, "bad sample %q", sc.Text())
		s := hostSample{wall: number(f[0]), cpu: cpuSeconds(f[1]), load: positive(f[2]), count: number(f[5]), tag: "start"}
		_ = positive(f[3])
		_ = positive(f[4])
		check(s.wall > 0 && s.count >= 0, "invalid time or count")
		if len(f) > 6 {
			check(strings.HasPrefix(f[6], "tag="), "missing tag")
			s.tag = strings.TrimPrefix(f[6], "tag=")
		}
		if len(f) == 9 {
			s.pos, s.layer = number(f[7]), number(f[8])
			check(s.pos > 0 && s.pos <= 2048 && s.layer >= 1 && s.layer <= 24, "bad layer marker")
		}
		if len(samples) > 0 {
			prev := samples[len(samples)-1]
			check(s.wall > prev.wall && s.cpu >= prev.cpu, "invalid counter or clock jump")
		}
		samples = append(samples, s)
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
	check(len(samples) >= 7, "too few samples")
	return samples
}

func host(path string) {
	s := loadSamples(path)
	var busy, load []float64
	var other int
	var subset [3][]float64
	for _, x := range s {
		if x.count > 1 {
			other++
		}
		load = append(load, x.load)
	}
	fmt.Println("elapsed_s end_tag last_pos layer delta_wall_s process_cpu_s core_equiv load1_mean samples_with_multiple_qemu")
	for i := 6; i < len(s); i += 6 {
		begin, end := s[i-6], s[i]
		ds, dc := end.wall-begin.wall, end.cpu-begin.cpu
		ratio := dc / float64(ds)
		busy = append(busy, ratio)
		var avg float64
		k := 0
		for _, x := range s[i-5 : i+1] {
			avg += x.load / 6
			if x.count > 1 {
				k++
			}
		}
		bucket := 1
		if k == 0 {
			bucket = 0
		} else if k == 6 {
			bucket = 2
		}
		subset[bucket] = append(subset[bucket], ratio)
		fmt.Printf("%d %s %d %d %d %.2f %.4f %.3f %d\n", end.wall-s[0].wall, end.tag, end.pos, end.layer, ds, dc, ratio, avg, k)
	}
	last := s[len(s)-1]
	ds, dc := last.wall-s[0].wall, last.cpu-s[0].cpu
	fmt.Printf("all samples=%d wall_s=%d process_cpu_s=%.2f core_equiv=%.4f load1_min=%.2f load1_max=%.2f multiple_qemu=%d\n", len(s), ds, dc, dc/float64(ds), slices.Min(load), slices.Max(load), other)
	describe := func(label string, x []float64) {
		if len(x) > 0 {
			fmt.Printf("%s windows=%d min=%.4f median=%.4f max=%.4f\n", label, len(x), slices.Min(x), median(x), slices.Max(x))
		}
	}
	describe("all_complete", busy)
	for i, label := range []string{"no_multiple", "some_multiple", "all_multiple"} {
		describe(label, subset[i])
	}
}
