//go:build ignore

package main

import "fmt"

func measuredClock(hz int) bool { return hz > 0 && hz < 0xffffffff }

func clockReport(rows []sample) {
	fields := []string{"start", "end", "idle", "request_start", "request_end", "request_idle", "max", "min"}
	check(len(rows) == 4, "incomplete SDRAM test")
	fmt.Println("question\tarm_run_Hz\tarm_end_Hz\tarm_idle_Hz\tv3d_Hz\tram_start_Hz\tram_end_Hz\tram_idle_Hz\tram_requested_start_Hz\tram_requested_end_Hz\tram_requested_idle_Hz\tram_max_Hz\tram_min_Hz\tmeasured_run")
	for _, r := range rows {
		check(r.variant == "clocks" && r.stage == "dev" && r.opt == "D" && r.pass == 1, "wrong SDRAM probe")
		s := r.s
		fmt.Printf("%d\t%d\t%d\t%d\t%d", r.q, s["run_arm"], s["end_arm"], s["idle_arm"], s["v3d"])
		for _, k := range fields {
			f := "sdram_" + k
			x, ok := s[f]
			check(ok && x >= 0 && x <= 0xffffffff, "missing or invalid clock %s", f)
			fmt.Printf("\t%d", x)
		}
		fmt.Printf("\t%t\n", measuredClock(s["sdram_start"]) && measuredClock(s["sdram_end"]))
	}
}
