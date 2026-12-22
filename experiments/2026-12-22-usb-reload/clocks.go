package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (d *device) recordClock(name, s string) error {
	lines := strings.Split(s, "\n")
	if len(lines) != 6 || !strings.HasPrefix(lines[4], "clocks ") {
		return fmt.Errorf("diagnostic firmware required, got %q", s)
	}
	v := fields(lines[4])
	for _, key := range []string{"hi", "lo", "cycles", "probe_us", "timeout"} {
		if _, ok := v[key]; !ok {
			return fmt.Errorf("missing timer field %q", key)
		}
	}
	if v["probe_us"] <= 0 {
		return fmt.Errorf("invalid probe duration")
	}
	stamp := float64(uint64(v["hi"])<<32|uint64(v["lo"])) / 1e6
	mhz := float64(v["cycles"]) / float64(v["probe_us"])
	seconds := time.Since(d.start).Seconds()
	header := "name,host_s,timer_s,cycles,probe_us,ccnt_mhz,arm_hz,core_hz,v3d_hz,sdram_hz,temp_mc,throttled,timeout"
	keys := []string{"arm", "core", "v3d", "sdram", "temp_mc", "throttled", "timeout"}
	if _, ok := v["boost_error"]; ok {
		extra := []string{"boost_error", "up_us", "down_us", "run_arm", "run_core", "run_v3d", "end_arm", "end_core", "end_v3d"}
		keys = append(keys, extra...)
		header += "," + strings.Join(extra, ",")
	}
	if name == "initial" || name == "start" {
		fmt.Fprintln(d.clocks, header)
	}
	fmt.Fprintf(d.clocks, "%s,%.4f,%.6f,%d,%d,%.3f", name, seconds, stamp, v["cycles"], v["probe_us"], mhz)
	for _, key := range keys {
		if val, ok := v[key]; ok {
			fmt.Fprintf(d.clocks, ",%d", val)
		} else {
			fmt.Fprint(d.clocks, ",na")
		}
	}
	fmt.Fprintln(d.clocks)
	if v["boost_error"]&4 != 0 {
		return fmt.Errorf("firmware could not confirm idle clock restoration: %s", lines[4])
	}
	return nil
}

func (d *device) diagnostic(late64 bool) error {
	log, e := os.Create(filepath.Join(d.files, "clocks.csv"))
	if e != nil {
		return e
	}
	defer log.Close()
	d.clocks = log
	if late64 {
		return d.late()
	}
	if e := d.reconnect(); e != nil {
		return e
	}
	until := func(ms int) { time.Sleep(time.Until(d.start.Add(time.Duration(ms) * time.Millisecond))) }
	until(5400)
	if _, e := d.usb("initial", "--qpu"); e != nil {
		return e
	}
	for i, sec := range []int{6, 10, 14} {
		until(sec * 1000)
		if e := d.pair("fast_pre", i%2 == 0); e != nil {
			return e
		}
	}
	until(18000)
	if e := d.reload("early"); e != nil {
		return e
	}
	for i, sec := range []int{29, 35, 41, 47} {
		until(sec * 1000)
		if e := d.pair("fast_post", i%2 != 0); e != nil {
			return e
		}
	}
	// Poll without generation at the nominal crossover. The host and
	// system timer have different zero points. Record both on each read.
	for i := 0; i <= 60; i++ {
		until(52000 + 200*i)
		if _, e := d.usb(fmt.Sprintf("tick%02d", i), "--qpu"); e != nil {
			return e
		}
	}
	for i, sec := range []int{66, 72, 78, 84} {
		until(sec * 1000)
		if e := d.pair("slow_pre", i%2 != 0); e != nil {
			return e
		}
	}
	until(90000)
	if e := d.reload("late"); e != nil {
		return e
	}
	for i, sec := range []int{101, 107, 113} {
		until(sec * 1000)
		if e := d.pair("slow_post", i%2 == 0); e != nil {
			return e
		}
	}
	return nil
}
