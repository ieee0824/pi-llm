// Profile the best-case gain from a causal prompt lookup drafter.
// The oracle cost column prices an entire group as a single forward pass.
package main

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

type trace struct{ input, output []int }

func integers(s []string) []int {
	var r []int
	for _, v := range s {
		x, e := strconv.Atoi(v)
		if e != nil {
			panic(e)
		}
		r = append(r, x)
	}
	return r
}
func traces(name string) []trace {
	f, e := os.Open(name)
	if e != nil {
		panic(e)
	}
	defer f.Close()
	var r []trace
	seen := map[string]bool{}
	var p trace
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		v := strings.Fields(sc.Text())
		if len(v) == 0 {
			continue
		}
		switch v[0] {
		case "INPUT":
			p = trace{input: integers(v[1:])}
		case "TOKEN":
			p.output = append(p.output, integers(v[2:3])[0])
		case "RESULT":
			key := fmt.Sprint(p.input)
			if !seen[key] {
				r = append(r, p)
				seen[key] = true
			}
			p = trace{}
		}
	}
	if sc.Err() != nil || len(p.input) > 0 || len(r) == 0 {
		panic("incomplete " + name)
	}
	return r
}

// Only tokens already present in history may be proposed. Prefer the
// longest matching suffix, resolving ties by the most recent occurrence.
func lookup(history []int, width, minMatch int) []int {
	for k := min(8, len(history)-1); k >= minMatch; k-- {
		for end := len(history) - 1; end >= k; end-- {
			if slices.Equal(history[end-k:end], history[len(history)-k:]) {
				return history[end:min(len(history), end+width-1)]
			}
		}
	}
	return nil
}
func main() {
	for _, path := range os.Args[1:] {
		r := traces(path)
		fmt.Printf("%s, unique=%d\n", path, len(r))
		for _, width := range []int{2, 4, 8} {
			for _, minMatch := range []int{1, 2, 3} {
				n, steps, tried, accepted, no := 0, 0, 0, 0, 0
				for _, p := range r {
					hist := append(slices.Clone(p.input), p.output[0])
					for rest := p.output[1:]; len(rest) > 0; {
						draft := lookup(hist, min(width, len(rest)), minMatch)
						if len(draft) == 0 {
							no++
						}
						k := 0
						for k < len(draft) && draft[k] == rest[k] {
							k++
						}
						tried += len(draft)
						accepted += k
						steps++
						n += 1 + k
						hist = append(hist, rest[:k+1]...)
						rest = rest[k+1:]
					}
				}
				fmt.Printf("  width=%d min=%d accepted=%d/%d plain=%d calls=%d tokens=%d optimistic=%.3fx\n", width, minMatch, accepted, tried, no, steps, n, float64(n)/float64(steps))
			}
		}
	}
}
