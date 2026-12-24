// Read the board transcript and reproduce the matched-window statistics.
// go run . board.log > results.tsv   (from this directory)
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func require(b bool, context string) {
	if !b {
		panic(context)
	}
}
func integer(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		panic(err)
	}
	return n
}
func fields(x []string) map[string]int {
	m := map[string]int{}
	for _, v := range x {
		k, s, ok := strings.Cut(v, "=")
		if ok && k != "lang" {
			m[k] = integer(s)
		}
	}
	return m
}

type token struct {
	sig, id string
	piece   []byte
	time    int
}
type trial struct {
	input                         string
	n, inputN, first, total, temp int
	seq                           []token
}
type stat struct{ n, us, chars, bytes, cols int }

func (s stat) tps() float64 { return 1e6 * float64(s.n) / float64(s.us) }
func (s stat) cps() float64 { return 1e6 * float64(s.chars) / float64(s.us) }
func (s *stat) add(t stat) {
	s.n += t.n
	s.us += t.us
	s.chars += t.chars
	s.bytes += t.bytes
	s.cols += t.cols
}
func window(q *trial, n int) (stat, int, []byte) {
	var b []byte
	for _, t := range q.seq[1:n] {
		b = append(b, t.piece...)
	}
	raw := len(b)
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	if !utf8.Valid(b) {
		i := len(b) - 1
		for i > 0 && !utf8.RuneStart(b[i]) {
			i--
		}
		require(!utf8.FullRune(b[i:]) && utf8.Valid(b[:i]), "invalid interior UTF-8")
		b = b[:i]
	}
	// Exploratory, explicit width model for this sample only. Ignore CR/LF
	// and line wrapping. This gives a count of drawn cells, not cursor travel.
	cols := 0
	for _, ch := range string(b) {
		switch {
		case ch == '\n' || ch == '\r':
		case ch >= 32 && ch <= 126:
			cols++
		case ch >= 0x3000 && ch <= 0x30ff || ch >= 0x4e00 && ch <= 0x9fff || ch >= 0xff01 && ch <= 0xff60:
			cols += 2
		default:
			panic(fmt.Sprintf("no width assumption for %U", ch))
		}
	}
	return stat{n - 1, q.seq[n-1].time - q.first, utf8.RuneCount(b), raw, cols}, raw - len(b), b
}

func main() {
	require(len(os.Args) == 2, "usage: go run . board.log")
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	var results [6][2][2]trial
	var q *trial
	var count, pieces, profiles int
	var ok, ready bool
	for scanner.Scan() {
		l := scanner.Text()
		x := strings.Fields(l)
		if len(x) == 0 {
			continue
		}
		switch x[0] {
		case "BOARD":
			ready = l == "BOARD ready image=1295e414 model=96b9bf49 layout=q4x16 mode=Y crc=e6d9b407"
		case "LANG":
			require(ready && q == nil && count < 24, l)
			m := fields(x[1:5])
			p, i := m["pass"]-1, m["pair"]-1
			j := count
			if j >= 12 {
				j = 23 - j
			}
			k := (j + i) % 2
			require(i == j/2 && p == count/12 && x[3] == "lang="+[]string{"ja", "en"}[k], l)
			q = &results[i][k][p]
			q.inputN = m["n"]
			count++
			pieces = 0
			profiles = 0
		case "INPUT":
			require(len(x) == 1+q.inputN, l)
			q.input = l
		case "PREFIX":
			require(x[1] == "0", l)
		case "PROFILE":
			m := fields(x[3:])
			profiles++
			require(x[1] == "Y" && integer(x[2]) == profiles && m["calls"] == 265 && m["cpu"] == 0 && m["gate_jobs"] == 24, l)
		case "TOKEN":
			require(len(x) == 7 && integer(x[1]) == len(q.seq)+1, l)
			t := integer(x[6])
			require(len(q.seq) == 0 || q.seq[len(q.seq)-1].time < t, l)
			q.seq = append(q.seq, token{sig: strings.Join(x[2:6], " "), id: x[2], time: t})
		case "PIECE":
			pieces++
			k := pieces - 1
			require(integer(x[1]) == pieces && q.seq[k].id == x[2], l)
			if len(x) == 4 {
				b, e := hex.DecodeString(x[3])
				if e != nil {
					panic(e)
				}
				q.seq[k].piece = b
			}
		case "STATS":
			m := fields(x[1:])
			q.n = m["tokens"]
			q.first = m["first_us"]
			q.total = m["total_us"]
			q.temp = m["temp_mc"]
			require(q.input != "" && q.n == len(q.seq) && q.n == profiles && q.n == pieces && q.n <= 24 && m["flags"]&15 == 0 && m["boost_error"] == 0, l)
			require(q.n == 0 || (q.seq[0].time == q.first && q.total-q.first == m["decode_us"] && q.total >= q.seq[q.n-1].time), l)
			q = nil
		case "PASS":
			ok = true
		}
	}
	if err := scanner.Err(); err != nil {
		panic(err)
	}
	require(ok && count == 24 && q == nil, "incomplete or unverified transcript")
	fmt.Println("pair\tlanguage\tpass\tinput_tokens\tgenerated\tcommon_N\tfirst_us\tsteps\tdecode_us\tbytes\tdropped_bytes\tcodepoints\ttokens_s\tcodepoints_s\ttemp_mc\tdrawn_cells\ttext_after_first_quoted")
	var diffs []float64
	var sum [2]stat
	for i, rows := range results {
		n := 24
		for _, a := range rows {
			require(a[0].input == a[1].input && a[0].inputN == rows[0][0].inputN, "input identity/length")
			n = min(n, a[0].n, a[1].n)
			same := a[0].n == a[1].n
			for j := 0; j < min(a[0].n, a[1].n); j++ {
				u, v := a[0].seq[j], a[1].seq[j]
				same = same && u.sig == v.sig && bytes.Equal(u.piece, v.piece)
			}
			if !same {
				fmt.Fprintln(os.Stderr, "output differs across passes", i+1, a[0].input)
			}
		}
		if n < 8 {
			fmt.Fprintln(os.Stderr, "inconclusive, too short", i+1, n)
			continue
		}
		var pair [2]stat
		for k, row := range rows {
			for p, q := range row {
				r, dropped, b := window(&q, n)
				pair[k].add(r)
				sum[k].add(r)
				fmt.Printf("%d\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%d\t%d\t%q\n", i+1, []string{"ja", "en"}[k], p+1, q.inputN, q.n, n, q.first, r.n, r.us, r.bytes, dropped, r.chars, r.tps(), r.cps(), q.temp, r.cols, b)
			}
		}
		d := 100 * (float64(pair[1].us)/float64(pair[0].us) - 1)
		diffs = append(diffs, d)
		fmt.Fprintf(os.Stderr, "pair %d: ja %.5f en %.5f tok/s, us/step delta %+.5f%%; cps %.4f %.4f\n", i+1, pair[0].tps(), pair[1].tps(), d, pair[0].cps(), pair[1].cps())
	}
	if len(diffs) != 6 {
		fmt.Fprintln(os.Stderr, "study incomplete")
		return
	}
	slices.Sort(diffs)
	fmt.Fprintf(os.Stderr, "median delta %+.6f%%\n", (diffs[2]+diffs[3])/2)
	for k, s := range sum {
		fmt.Fprintf(os.Stderr, "%s: %+v %.6f tok/s %.6f cp/s %.6f B/s %.6f cells/s\n", []string{"ja", "en"}[k], s, s.tps(), s.cps(), 1e6*float64(s.bytes)/float64(s.us), 1e6*float64(s.cols)/float64(s.us))
	}
}
