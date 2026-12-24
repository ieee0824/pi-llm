// Compare a raw --qwen --trace transcript with the independent Mac reference.
// Only compare scores on the same prefix. Stop comparing that example when
// the first ID diverges. Timings include EOS exactly as reported by the Pi.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

type Token struct {
	ID, Runner    int
	Logit, Second float32
}
type Sample struct {
	InputIDs []int
	Tokens   []Token
}
type Record struct {
	File                                               string
	Question                                           int
	Input, Reused, Predictions, Matched, RunnerMatched int
	MaxLogitError                                      float64
	FirstUS, DecodeUS, TotalUS                         int
	TokS                                               float64
}

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func integer(s string) int { i, e := strconv.Atoi(s); check(e); return i }
func score(s string) float32 {
	v, e := strconv.ParseUint(s, 16, 32)
	check(e)
	return math.Float32frombits(uint32(v))
}
func main() {
	overflow := flag.String("overflow", "", "one log expected to start with a rejected oversized request")
	flag.Parse()
	if flag.NArg() < 2 {
		panic("audit [-overflow log] mac-q4.jsonl [traces...]")
	}
	ref, e := os.Open(flag.Arg(0))
	check(e)
	defer ref.Close()
	scan := bufio.NewScanner(ref)
	var samples []Sample
	for scan.Scan() {
		var ex Sample
		check(json.Unmarshal(scan.Bytes(), &ex))
		samples = append(samples, ex)
	}
	check(scan.Err())
	wantOverflow := *overflow != ""
	for _, path := range flag.Args()[1:] {
		f, e := os.Open(path)
		check(e)
		lines := bufio.NewScanner(f)
		lines.Buffer(make([]byte, 16384), 4<<20)
		var r *Record
		complete := 0
		for lines.Scan() {
			v := strings.Fields(lines.Text())
			if len(v) == 0 {
				continue
			}
			switch v[0] {
			case "INPUT":
				if r != nil {
					panic("incomplete trace")
				}
				ids := make([]int, len(v)-1)
				for i, s := range v[1:] {
					ids[i] = integer(s)
				}
				ix := slices.IndexFunc(samples, func(x Sample) bool { return slices.Equal(x.InputIDs, ids) })
				if ix < 0 {
					panic("unknown tokenization: " + path)
				}
				r = &Record{File: path, Question: ix + 1, Input: len(ids)}
			case "PREFIX":
				r.Reused = integer(v[1])
			case "TOKEN":
				i := r.Predictions
				if integer(v[1]) != i+1 {
					panic("out-of-order token")
				}
				r.Predictions++
				if i >= len(samples[r.Question-1].Tokens) || i != r.Matched {
					continue
				}
				t := samples[r.Question-1].Tokens[i]
				if t.ID != integer(v[2]) {
					continue
				}
				r.Matched++
				if t.Runner == integer(v[4]) {
					r.RunnerMatched++
				}
				r.MaxLogitError = max(r.MaxLogitError, math.Abs(float64(t.Logit-score(v[3]))))
			case "STATS":
				vals := map[string]int{}
				for _, item := range v[1:] {
					k, s, _ := strings.Cut(item, "=")
					vals[k] = integer(s)
				}
				r.FirstUS, r.DecodeUS, r.TotalUS = vals["first_us"], vals["decode_us"], vals["total_us"]
				if r.FirstUS+r.DecodeUS != r.TotalUS || vals["tokens"] != r.Predictions {
					panic("bad timer")
				}
				if r.Predictions > 1 {
					r.TokS = float64(r.Predictions-1) * 1e6 / float64(r.DecodeUS)
				}
			case "RESULT":
				if r == nil || r.TotalUS == 0 {
					panic("invalid result")
				}
				check(json.NewEncoder(os.Stdout).Encode(r))
				r = nil
				complete++
			case "ERROR", "FAULT":
				if wantOverflow && path == *overflow && r == nil && complete == 0 && lines.Text() == "ERROR context" {
					wantOverflow = false
					continue
				}
				panic(lines.Text())
			}
		}
		check(lines.Err())
		check(f.Close())
		if r != nil || complete == 0 {
			panic("unfinished trace " + path)
		}
	}
	if wantOverflow {
		panic("missing expected context rejection")
	}
}
