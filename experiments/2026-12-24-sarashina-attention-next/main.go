// Validate and summarize the saved test transcripts without a device,
// model, or simulator. Only measurements from identical builds are pooled.
// A separate shipping log can be checked for matching predictions.
package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

func require(ok bool, msg string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(msg, args...))
	}
}

func integer(s string) int {
	v, err := strconv.Atoi(s)
	require(err == nil && v >= 0, "invalid nonnegative integer %q", s)
	return v
}

type fields map[string]string

func parse(words []string) fields {
	r := fields{}
	for _, s := range words {
		k, v, ok := strings.Cut(s, "=")
		require(ok && k != "" && v != "" && r[k] == "", "invalid field %q", s)
		r[k] = v
	}
	return r
}
func (f fields) num(k string) int { return integer(f[k]) }

type run struct {
	kind, mode, image string
	board, virtual    bool
}

func scan(data []byte) (run, []string) {
	var r run
	var starts, ends, done, ready, packed, verified int
	var study fields
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, line := range lines {
		w := strings.Fields(line)
		if len(w) == 0 {
			continue
		}
		if strings.HasPrefix(w[0], "pack_us=") {
			require(parse(w)["packed_crc"] == "e6d9b407", "bad pack")
			packed++
		}
		switch w[0] {
		case "===":
			require(len(w) == 3 && w[1] == "RUN" && (w[2] == "TestAttentionStudyBoard" || w[2] == "TestAttentionStudyQEMU"), "unexpected test")
			starts++
			r.board = w[2] == "TestAttentionStudyBoard"
		case "STUDY":
			require(study == nil, "extra study")
			study = parse(w[1:])
		case "ICOUNT":
			require(line == "ICOUNT virtual_ns_per_instruction=16", "unexpected icount")
			r.virtual = true
		case "QEMU", "BOARD":
			require(w[1] == "ready" && (w[0] == "BOARD") == r.board, "target mismatch")
			f := parse(w[2:])
			require(f["model"] == "96b9bf49" && f["layout"] == "q4x16" && (!r.board || f["mode"] == "Y" && f["crc"] == "e6d9b407"), "weights/layout changed")
			r.image = f["image"]
			ready++
		case "source=ram":
			f := parse(w)
			require(f["model_crc"] == "96b9bf49" && f.num("model_bytes") == 290107570 && f["phase"] == "idle" && f["valid"] == "true" && strings.Contains(string(data), "BOARD ready image="+f["image_crc"]+" "), "RAM image mismatch")
			verified++
		case "Macで配置済み":
			require(strings.Contains(line, "crc=e6d9b407"), "bad prepack")
			packed++
		case "[done]":
			done++
		case "PASS":
			ends++
		case "FAIL", "ERROR", "panic:":
			panic(line)
		}
	}
	require(r.board == (study["board"] == "true") && !(r.board && r.virtual), "invalid target")
	require(len(r.image) == 8 && ready == 1 && starts == 1 && ends == 1 && done > 0, "truncated or mixed logs")
	if r.board {
		require(verified == 2 && packed == 2 && strings.Count(string(data), "mode=Y gpu_checked=true arm_mib=448 layout=q4x16") == 2, "incomplete board checks")
	} else {
		require(packed == 1 && r.image == study["image"], "sim image mismatch")
	}
	r.kind, r.mode = study["kind"], study["mode"]
	require(r.kind != "" && r.mode != "", "no study metadata")
	return r, lines
}

func median[T int | float64](v []T) float64 {
	x := slices.Clone(v)
	slices.Sort(x)
	return (float64(x[(len(x)-1)/2]) + float64(x[len(x)/2])) / 2
}

type key struct{ end, n, c int }
type samples struct {
	us, qk, sm, pv []int
	frames         int
}

func (s *samples) add(t int, f fields) {
	s.us = append(s.us, t)
	if f != nil {
		s.qk = append(s.qk, f.num("qk"))
		s.sm = append(s.sm, f.num("sm"))
		s.pv = append(s.pv, f.num("pv"))
	}
}

type study struct {
	run
	keys   []key
	rows   map[key]*samples
	checks map[[3]int]uint64
}

func (s *study) bucket(k key) *samples {
	if s.rows[k] == nil {
		s.rows[k] = new(samples)
		s.keys = append(s.keys, k)
	}
	return s.rows[k]
}
func (s *study) match(k [3]int, v int) {
	require(v <= math.MaxUint32, "invalid CRC")
	if crc, ok := s.checks[k]; ok {
		require(crc == uint64(v), "output mismatch at %v", k)
	}
	s.checks[k] = uint64(v)
}

func (s *study) print() {
	fmt.Printf("kind=%s mode=%s image=%s board=%t virtual=%t\n", s.kind, s.mode, s.image, s.board, s.virtual)
	fmt.Println("end n case frames reps    min_ms median_ms    max_ms reduction wins  QK_ms SM_ms PV_ms")
	for _, k := range s.keys {
		m := s.rows[k]
		ref := s.rows[key{k.end, k.n, 0}].us
		w := 0
		for j, v := range m.us {
			if v < ref[j] {
				w++
			}
		}
		fmt.Printf("%4d %2d %4d %5d %4d %9.3f %9.3f %9.3f %8.2f%% %4d", k.end, k.n, k.c, m.frames, len(ref), float64(slices.Min(m.us))/1000, median(m.us)/1000, float64(slices.Max(m.us))/1000, 100*(1-median(m.us)/median(ref)), w)
		if len(m.sm) > 0 && slices.Max(m.sm) > 0 {
			fmt.Printf(" %7.3f %7.3f %7.3f", median(m.qk)/1000, median(m.sm)/1000, median(m.pv)/1000)
		}
		fmt.Println()
	}
}
func readLog(path string) (run, []string) {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return scan(data)
}

func measure(paths []string) *study {
	s := &study{rows: map[key]*samples{}, checks: map[[3]int]uint64{}}
	for i, path := range paths {
		r, lines := readLog(path)
		if strings.HasPrefix(r.mode, "short-") || strings.HasPrefix(r.mode, "gate-") || r.mode == "input-check" {
			require(i == 0, "unexpected independent test")
			var live []trial
			if len(paths) > 1 {
				require(len(paths) == 2 && (r.mode == "short-check" || (r.mode == "short-live" && r.kind == "prior")), "compare paired or prior with live")
				h, l := readLog(paths[1])
				require(h.mode == "short-live" && h.board == r.board && h.virtual == r.virtual && h.kind != r.kind && h.image != r.image, "incompatible short comparison")
				live = readTrials(h, l)
				require(len(live) == 4, "incomplete shipping image test")
				summarizeIndependent(h, live, nil)
			}
			summarizeIndependent(r, readTrials(r, lines), live)
			return nil
		}
		if i == 0 {
			s.run = r
		}
		require(r == s.run, "mixed runs: %v vs %v", r, s.run)
		if strings.HasPrefix(r.mode, "full") {
			require(i == 0 && (len(paths) == 1 || len(paths) == 2 && r.mode == "full"), "compare full with full-live")
			base := summarizeFull(r, lines)
			if len(paths) == 2 {
				h, l := readLog(paths[1])
				require(h.mode == "full-live" && h.board == r.board && h.virtual == r.virtual && h.image != r.image, "not a shipping log on the same engine")
				other := summarizeFull(h, l)
				require(len(base) == len(other), "missing requests")
				for n, want := range base {
					require(equalOutput(want, other[n]), "changed result for n=%d", n)
				}
				fmt.Println("shipping image matches all staged, short, boundary and continuation requests")
			}
			return nil
		}
		var rows []fields
		prefix := "KVFAST"
		if strings.HasPrefix(r.mode, "p-") {
			prefix = "Q4CPU"
		}
		for _, line := range lines {
			if strings.HasPrefix(line, prefix+" ") {
				rows = append(rows, parse(strings.Fields(line)[1:]))
			}
		}
		pos := 0
		next := func() fields {
			require(pos < len(rows), "missing record at %d", pos)
			v := rows[pos]
			pos++
			require(v.num("us") > 0, "empty timer at %d", pos)
			return v
		}
		if prefix == "Q4CPU" {
			s.projections(next)
		} else {
			s.layer(next)
		}
		require(pos == len(rows), "unexpected extra records")
	}
	return s
}

func main() {
	if len(os.Args) == 4 && os.Args[1] == "host" {
		reportHost(os.Args[2], os.Args[3])
		return
	}
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: go run . log [replicate-log ...] | go run . host qemu.log samples.txt")
		os.Exit(2)
	}
	if s := measure(os.Args[1:]); s != nil {
		s.print()
	}
}
