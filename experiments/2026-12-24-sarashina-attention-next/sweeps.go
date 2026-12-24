package main

import "strings"

func order(cases []int, step, rep int) int {
	if rep%2 != 0 {
		step = len(cases) - step - 1
	}
	return cases[step]
}

func (s *study) layer(next func() fields) {
	base, _, _ := strings.Cut(s.kind, "-")
	methods := map[string][]int{
		"s1": {0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, "s2": {0, 4, 10, 11, 12, 13, 14, 15},
		"s3": {0, 15, 16, 17, 18, 19, 20, 21, 22}, "s4": {0, 1, 2, 3, 4, 5, 6, 7},
		"s5": {0, 1, 2, 3, 4}, "v2": {0, 6, 23, 24, 25, 26, 27, 28, 29, 30},
		"v3": {0, 26, 31, 32, 33, 34, 35, 36, 37}, "v4": {0, 38, 39, 40, 41, 42, 43, 44},
		"v5": {0, 42, 45, 46, 47, 48, 49, 50, 51, 52}, "cv": {0, 1}, "cs": {0, 1}, "cf": {0, 1},
	}
	methods["v1"] = methods["s1"]
	ids := methods[base]
	require(len(ids) > 0, "unexpected image %q", s.kind)
	repetitions, ends, timed := 4, []int{1537}, 1
	switch s.mode {
	case "smoke":
		repetitions, ends = 1, []int{39}
	case "dev":
		if base == "s4" || base == "s5" {
			repetitions = 2
		}
	case "confirm":
		repetitions, ends, timed = 6, []int{16, 131, 2047, 2048}, 0
	case "breakdown":
		repetitions, ends = 6, []int{2047}
	default:
		panic(s.mode)
	}
	for _, end := range ends {
		for _, n := range []int{1, 16} {
			for rep := 0; rep < repetitions; rep++ {
				for i := range ids {
					f := next()
					id := order(ids, i, rep)
					require(f.num("end") == end && f.num("n") == n && f.num("rep") == rep && f.num("case") == id && f.num("timed") == timed, "out of sequence: %v", f)
					s.match([3]int{end, n, 0}, f.num("crc"))
					total := f.num("put") + f.num("zero") + f.num("poll") + f.num("qk") + f.num("sm") + f.num("pv")
					require(total <= f.num("us") && (total > 0) == (timed == 1), "bad stage time: %v", f)
					s.bucket(key{end, n, id}).add(f.num("us"), f)
				}
			}
		}
	}
}

func framesFor(mode string, n int) []int {
	switch mode {
	case "p-smoke":
		return []int{26, 28, 35, 36, 314}
	case "p-dev":
		return []int{26, 27, 28, 29, 31, 32, 33, 34, 35, 36, 314}
	case "p-check":
		if n == 16 {
			return []int{110, 111, 112, 113, 115, 116, 117, 118, 119, 120, 338}
		}
	default:
		panic(mode)
	}
	// 25 embedding frames, 24 layers with 10 projections and two
	// non-matrix records each, then final norm and 25 output tiles.
	var indices []int
	for layer := 0; layer < 24; layer++ {
		for _, j := range []int{1, 2, 3, 4, 6, 7, 8, 9, 10, 11} {
			indices = append(indices, 25+12*layer+j)
		}
	}
	for i := 314; i <= 338; i++ {
		indices = append(indices, i)
	}
	return indices
}

func (s *study) projections(next func() fields) {
	ids := map[string][]int{"p1": {0, 1, 2}, "p2": {0, 1, 3, 4, 5, 6}, "p3": {0, 7, 8}, "pc": {0, 1}, "pcv": {0, 1}}[s.kind]
	repetitions := map[string]int{"p-smoke": 1, "p-dev": 4, "p-check": 6}[s.mode]
	require(len(ids) > 0 && repetitions > 0, "unexpected projection run")
	shapes := map[int][3]int{}
	for _, n := range []int{1, 16} {
		for rep := 0; rep < repetitions; rep++ {
			totals := map[int]int{}
			count := 0
			for _, i := range framesFor(s.mode, n) {
				keep := s.mode != "p-check" || i >= 37 && i != 314
				if keep {
					count++
				}
				for j := range ids {
					id := order(ids, j, rep)
					f := next()
					require(f.num("n") == n && f.num("rep") == rep && f.num("case") == id && f.num("index") == i, "out of sequence: %v", f)
					shape := [3]int{f.num("m"), f.num("k"), f.num("group")}
					if prev, ok := shapes[i]; ok {
						require(shape == prev, "shape mismatch at %d", i)
					}
					shapes[i] = shape
					s.match([3]int{0, n, i}, f.num("crc"))
					if keep {
						totals[id] += f.num("us")
					}
				}
			}
			for _, id := range ids {
				m := s.bucket(key{0, n, id})
				m.add(totals[id], nil)
				m.frames = count
			}
		}
	}
}
