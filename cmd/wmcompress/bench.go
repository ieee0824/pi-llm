package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type timed struct {
	name, format, program, file string
	bytes                       int
	seconds                     [7]float64
	checksum                    string
}

// One process per timed sample. It reads the complete model and warms the KV
// cache before measuring, then consumes the same 16 inputs as every other path.
func benchmark(rowMode bool) {
	var data []packing
	check(json.Unmarshal(read(work+"packed.json"), &data))
	models, formats, trials, filename := comparison, []string{"flat", "block", "fm"}, 3, "timing.csv"
	if rowMode {
		var extra []packing
		check(json.Unmarshal(read(work+"row.json"), &extra))
		data = append(data, extra...)
		models, formats, trials, filename = rowComparison, []string{"flat", "fm", "row"}, 7, "row-timing.csv"
	}
	sizes := map[string]int{}
	for _, p := range data {
		sizes[p.ID] = p.Bytes
	}
	var paths []timed
	for _, name := range append([]string{"I8", "F8"}, models...) {
		v := variants(name)[0]
		m := metadata(v)
		paths = append(paths, timed{name: name, format: "int8", program: "score" + v.suffix(), file: v.raw(), bytes: len(read(v.raw()))})
		if v.Method == 0 {
			continue
		}
		for _, format := range formats {
			id := name + "-" + format
			n := sizes[id]
			if format == "flat" {
				id, n = name, m.Bytes
			}
			require(n > 0, "missing size for %s", id)
			paths = append(paths, timed{name: name, format: format, program: "packed" + v.suffix(), file: work + id + ".wm4", bytes: n})
		}
	}
	row := read("ja/hundred/validation.u16")[:128]
	expected := map[string]string{}
	var result table
	head := []any{"id", "format", "resident_file_bytes"}
	for i := range trials {
		head = append(head, fmt.Sprintf("sec_%d", i+1))
	}
	result.row(append(head, "median_ms_per_position", "positions_per_second", "weighted_logits")...)
	for trial := range trials {
		for i := range paths {
			k := i
			if rowMode {
				k = (i + 5*trial) % len(paths)
				if trial%2 == 1 {
					k = len(paths) - 1 - k
				}
			} else if trial == 1 {
				k = len(paths) - 1 - i
			} else if trial == 2 {
				k = (i + len(paths)/2) % len(paths)
			}
			p := &paths[k]
			f := strings.Fields(string(native(p.program, "bench", p.file, row)))
			require(len(f) == 2, "invalid timing for %s", p.name)
			s, err := strconv.ParseFloat(f[0], 64)
			check(err)
			require(s > 0, "timer error")
			p.seconds[trial] = s
			if ref, ok := expected[p.name]; ok {
				require(f[1] == ref, "timed outputs differ: %s %s", p.name, p.format)
			}
			expected[p.name] = f[1]
			p.checksum = f[1]
		}
		fmt.Println("completed pass", trial+1)
	}
	for _, p := range paths {
		times := slices.Clone(p.seconds[:trials])
		slices.Sort(times)
		ms := times[trials/2] * 1000 / 16
		fields := []any{p.name, p.format, p.bytes}
		for _, s := range p.seconds[:trials] {
			fields = append(fields, s)
		}
		result.row(append(fields, ms, 1000/ms, p.checksum)...)
		fmt.Printf("%-6s %-5s %6.3f ms/position\n", p.name, p.format, ms)
	}
	result.save(filename)
}
