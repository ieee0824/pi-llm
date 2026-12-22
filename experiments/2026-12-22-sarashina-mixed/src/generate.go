//go:build sarafm

package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
)

func (m textModel) decoded(seq []int) string {
	var b strings.Builder
	for _, id := range seq {
		if v, ok := m.escape[id]; ok {
			b.WriteByte(v)
		} else {
			b.WriteString(strings.ReplaceAll(m.names[id], "▁", " "))
		}
	}
	return strings.ToValidUTF8(b.String(), "�")
}
func promptIDs(m textModel, s string) []int {
	ids := append([]int{9}, m.text(s)...)
	return append(ids, 2, 8)
}

type completion struct {
	ids  []int
	stop bool
}

// Greedy decoding on independent questions. Recompute each prefix with
// FP32 attention, avoiding any extra KV rounding in the quality comparison.
func generate(w *weights, v textModel, prompts []string, limit int) []completion {
	seq := make([][]int, len(prompts))
	out := make([]completion, len(prompts))
	for i, s := range prompts {
		seq[i] = promptIDs(v, s)
		require(len(seq[i])+limit <= 8192, "prompt too long")
	}
	w, _ = resident(w)
	w.attention = w.fast
	for range limit {
		var d dataset
		var idx []int
		for i, ids := range seq {
			if out[i].stop {
				continue
			}
			idx = append(idx, i)
			d.Begin = append(d.Begin, len(d.Tokens))
			d.Tokens = append(d.Tokens, ids...)
			d.Positions = append(d.Positions, len(d.Tokens)-1)
		}
		if len(idx) == 0 {
			break
		}
		d.Begin = append(d.Begin, len(d.Tokens))
		y := w.predict(d)
		for j, i := range idx {
			best, _ := normalize(y[j*w.V : (j+1)*w.V])
			if best == 2 {
				out[i].stop = true
				continue
			}
			seq[i] = append(seq[i], best)
			out[i].ids = append(out[i].ids, best)
		}
	}
	return out
}
func examples(names []string, dir string, limit int) {
	b, e := os.ReadFile("experiments/2026-12-22-sarashina-mixed/samples.txt")
	check(e)
	prompts := strings.Split(strings.TrimSpace(string(b)), "\n")
	require(len(prompts) == 8, "missing prompts")
	v := newTextModel()
	check(os.MkdirAll(path(dir), 0755))
	for _, name := range names {
		w := modelFor(name)
		out := generate(w, v, prompts, limit)
		check(w.file.Close())
		if limit == 64 {
			prev := csvRows(path("samples", name+".csv"))
			require(len(prev) == len(out), "sample count")
			for j, o := range out {
				n := iOf(prev[j][2])
				require(prev[j][1] == prompts[j] && n <= len(o.ids) && v.decoded(o.ids[:n]) == prev[j][4], "prefix mismatch %d", j+1)
				if prev[j][3] == "true" {
					require(o.stop && len(o.ids) == n, "EOS changed %d", j+1)
				}
			}
			fmt.Printf("prefix_checked=%d\n", len(prev))
		}
		var buf bytes.Buffer
		writer := csv.NewWriter(&buf)
		check(writer.Write([]string{"id", "question", "tokens", "eos", "answer"}))
		for i, o := range out {
			check(writer.Write([]string{strconv.Itoa(i + 1), prompts[i], strconv.Itoa(len(o.ids)), strconv.FormatBool(o.stop), v.decoded(o.ids)}))
		}
		writer.Flush()
		check(writer.Error())
		check(os.WriteFile(path(dir, name+".csv"), buf.Bytes(), 0644))
		fmt.Printf("model=%s examples=%d\n", name, len(prompts))
	}
}
func ask(args []string, compact bool) {
	require(len(args) == 3, "mix ask|ask-compact package-dir limit 'prompt'")
	dir, limit, prompt := args[0], iOf(args[1]), args[2]
	require(limit >= 1 && limit <= 512 && prompt != "", "limit must be 1..512 with nonempty input")
	arch := loadArchive(filepath.Join(dir, "model.sfm"), dir, 0)
	defer arch.close()
	v := textModelFrom(dir)
	if !compact {
		output := generate(arch.w, v, []string{prompt}, limit)[0]
		fmt.Println(v.decoded(output.ids))
		return
	}
	ids := promptIDs(v, prompt)
	n := len(ids) + limit
	require(n <= 8192, "context length")
	debug.SetMemoryLimit(arch.bytes + int64(n*arch.w.Layers*arch.w.Head*arch.w.KV*4) + 32<<20)
	w, raw, _ := arch.compact()
	kv := newKV(w.architecture, n)
	var y []float32
	for start := 0; start < len(ids); start += 128 {
		end := min(start+128, len(ids))
		y = kv.advance(w, ids[start:end], end == len(ids))
	}
	var out []int
	for pos := range limit {
		k, _ := normalize(y)
		if k == 2 {
			break
		}
		out = append(out, k)
		if pos+1 < limit {
			y = kv.advance(w, []int{k}, true)
		}
	}
	runtime.KeepAlive(raw)
	fmt.Println(v.decoded(out))
}
func init() {
	actions["examples"] = func(a []string) { examples(a, "samples", 32) }
	actions["extend"] = func(a []string) { examples(a, "samples64", 64) }
	actions["ask"] = func(a []string) { ask(a, false) }
	actions["ask-compact"] = func(a []string) { ask(a, true) }
}
