package main

import (
	"fmt"
	"slices"
)

// Same output for every loop and storage choice. This checks both the order
// of each rotation and reproducibility across normal and instruction clocks.
func formats(path string, virtual bool) []record {
	var rs []record
	var seenClock, done, ok bool
	scan(path, func(w []string) {
		switch w[0] {
		case "ICOUNT":
			require(parse(w[1:])["virtual_ns_per_instruction"] == 16, "bad icount mode")
			seenClock = true
		case "KVFORMAT":
			p := parse(w[1:])
			require(!done && p.sum("us") > 0 && p.sum("crc") > 0, "invalid format trial")
			_ = p.sum("end mode rep")
			rs = append(rs, p)
		case "[done]":
			done = true
		case "PASS":
			ok = true
		case "ERROR", "FAIL":
			panic("format probe failed")
		}
	})
	require(len(rs) == 175 && seenClock == virtual && done && ok, "incomplete experiment, or wrong clock")
	return rs
}

func reportFormats(wall, virtual []record) {
	require(len(wall) == 175 && len(wall) == len(virtual), "incomplete format comparison")
	fmt.Println("Same exact grid. Old BF16 = A, batch loop BF16 = B, K8V16 = K, K16V7 = V, K8V7 = KV.")
	fmt.Println("Medians of five. A-to-B includes scratch, layout, access and loop order. K/V deltas average both orders.")
	fmt.Println("clock end mode min median max output_crc")
	for j, rows := range [][]record{wall, virtual} {
		unit := []string{"ms", "Minstr"}[j]
		factor := []float64{1e-3, 1.0 / 16e3}[j]
		for idx, t := range []int{12, 64, 128, 256, 512, 1024, 2047} {
			var times [5][]float64
			start := 25 * idx
			crc := wall[start]["crc"]
			for i, r := range rows[start : start+25] {
				mode := (i/5 + i%5) % 5
				require(r["end"] == float64(t) && r["rep"] == float64(i/5) && r["mode"] == float64(mode) && r["crc"] == crc, "mismatched values, clock or order")
				times[mode] = append(times[mode], r["us"]*factor)
			}
			var med [5]float64
			for mode, rs := range times {
				slices.Sort(rs)
				med[mode] = rs[2]
				fmt.Printf("%s %d %s %.4f %.4f %.4f %.0f\n", unit, t, []string{"A", "B", "K", "V", "KV"}[mode], rs[0], rs[2], rs[4], crc)
			}
			a, b, k, v, kv := med[0], med[1], med[2], med[3], med[4]
			loop := b - a
			key := ((k - b) + (kv - v)) / 2
			value := ((v - b) + (kv - k)) / 2
			fmt.Printf("%s %d delta=%.4f loop=%.4f key=%.4f value=%.4f interaction=%.4f", unit, t, kv-a, loop, key, value, kv-k-v+b)
			if kv > a {
				fmt.Printf(" loop_share=%.2f%% key_share=%.2f%% value_share=%.2f%%", 100*loop/(kv-a), 100*key/(kv-a), 100*value/(kv-a))
			}
			fmt.Println()
		}
	}
}
