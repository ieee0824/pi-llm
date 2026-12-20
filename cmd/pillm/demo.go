package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strings"
)

func demo(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("expected kin, mix4 or swaps")
	}
	mode, seed, ask := args[0], "41", ""
	var data, swaps []string
	swapping := false
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--swap":
			if mode != "swaps" || swapping {
				return fmt.Errorf("unexpected --swap")
			}
			swapping = true
		case "--ask", "--seed":
			if i+1 == len(args) {
				return fmt.Errorf("missing argument to %s", args[i])
			}
			if args[i] == "--seed" {
				seed = args[i+1]
			} else {
				ask = args[i+1]
			}
			i++
		default:
			if swapping {
				swaps = append(swaps, args[i])
			} else {
				data = append(data, args[i])
			}
		}
	}
	if ask == "" || len(data) == 0 || !slices.Contains([]string{"41", "42", "43"}, seed) {
		return fmt.Errorf("provide input, --ask and optionally --seed 41, 42 or 43")
	}
	if mode == "swaps" {
		return swapDemo(data, swaps, ask, seed, out)
	}
	if mode != "kin" && mode != "mix4" {
		return fmt.Errorf("unknown demo %q", mode)
	}
	facts, q, e := parseKin(data, ask)
	if e != nil {
		return e
	}
	if _, e = kinFrame(facts, q); e != nil {
		return e
	}
	if len(facts) > 29 || len(q) > 8 {
		return fmt.Errorf("at most 29 facts and 7 relations per query")
	}
	r, e := loadRun(mode, seed)
	if e != nil {
		return e
	}
	if mode == "kin" {
		_, e = fmt.Fprintln(out, ask, "→", words[r.answer("correct", facts, q)])
		return e
	}
	for _, k := range []string{"A", "B", "C", "D"} {
		if _, e = fmt.Fprintln(out, k, words[r.answer(k, facts, q)]); e != nil {
			return e
		}
	}
	return nil
}

// Each event maps a person to another person or to a terminal output.
// The last twelve rows are implicit identities.
type swapTable [12][24]float32

func (m *kinNet) swapEvent(a, b int, scale float32) swapTable {
	var cache kvCache
	for i := range 4 {
		copy(cache[i/2][i%2][0][:], m.boundary[i*4:])
	}
	for i, id := range []int{a, b, 18} {
		m.forward(id, i, &cache)
	}
	var table swapTable
	for j := range table {
		x := m.forward(j, 3, &cache)
		rms(x[:], m.final)
		project(table[j][:], m.emb, x[:])
		// The first two coordinates of token 23 store the recurrent controls.
		table[j][23] = dot(x[2:], m.emb[186:192])
		for k := range table[j] {
			table[j][k] *= scale
		}
		softmax(table[j][:])
	}
	return table
}
func combineSwaps(a, b *swapTable, p float32) swapTable {
	var z swapTable
	for i := range z {
		for j := range z[i] {
			var ab, ba float32
			if j >= 12 {
				ab, ba = a[i][j], b[i][j]
			}
			for k := range 12 {
				ab += a[i][k] * b[k][j]
				ba += b[i][k] * a[k][j]
			}
			z[i][j] = p*ba + (1-p)*ab
		}
	}
	return z
}
func swapDemo(initial, changes []string, ask, seed string, out io.Writer) error {
	raw, e := os.ReadFile("ja/relations/splits.json")
	if e != nil {
		return e
	}
	var lex struct{ Tokens []string }
	if json.Unmarshal(raw, &lex) != nil || len(lex.Tokens) != 24 {
		return fmt.Errorf("invalid name vocabulary")
	}
	used := map[string]int{}
	var events [][2]int
	for _, s := range initial {
		a, c, ok := strings.Cut(s, "=")
		i, j := slices.Index(lex.Tokens[:12], a), slices.Index(lex.Tokens[12:18], c)
		_, duplicate := used[a]
		if !ok || i < 0 || j < 0 || duplicate {
			return fmt.Errorf("invalid assignment %q", s)
		}
		used[a] = i
		events = append(events, [2]int{i, j + 12})
	}
	for _, s := range changes {
		a, b, _ := strings.Cut(s, ",")
		i, ok := used[a]
		j, found := used[b]
		if !ok || !found || i == j {
			return fmt.Errorf("invalid exchange %q", s)
		}
		events = append(events, [2]int{i, j})
	}
	q, ok := used[ask]
	if !ok {
		return fmt.Errorf("unknown person %q", ask)
	}
	m, e := loadKin("ja/recurrent/wm_"+seed+".safetensors", 24)
	if e != nil {
		return e
	}
	p := 1 / (1 + float32(math.Exp(-4*float64(m.emb[184]))))
	scale := float32(math.Exp(float64(m.emb[185])))
	cache := map[[2]int]swapTable{}
	tables := make([]swapTable, len(events))
	for i, k := range events {
		if _, ok := cache[k]; !ok {
			cache[k] = m.swapEvent(k[0], k[1], scale)
		}
		tables[i] = cache[k]
	}
	for len(tables) > 1 {
		for j := 0; j < len(tables); j += 2 {
			if j+1 == len(tables) {
				tables[j/2] = tables[j]
			} else {
				tables[j/2] = combineSwaps(&tables[j], &tables[j+1], p)
			}
		}
		tables = tables[:(len(tables)+1)/2]
	}
	row := tables[0][q][:]
	id := slices.Index(row, slices.Max(row))
	answer := "判定不能"
	if id >= 12 && id < 18 {
		answer = lex.Tokens[id]
	}
	_, e = fmt.Fprintf(out, "%sの箱は%s。\n", ask, answer)
	return e
}
