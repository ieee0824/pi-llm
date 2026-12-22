//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"sort"
	"time"
	"unsafe"
)

// Keep questions intact. Each column of Begin is rebased to a fresh context.
func subset(d dataset, from, to int) dataset {
	a, b := d.Begin[from], d.Begin[to]
	lo, hi := sort.SearchInts(d.Positions, a), sort.SearchInts(d.Positions, b)
	relative := func(x []int) []int {
		y := slices.Clone(x)
		for i := range y {
			y[i] -= a
		}
		return y
	}
	return dataset{Tokens: d.Tokens[a:b], Begin: relative(d.Begin[from : to+1]), Positions: relative(d.Positions[lo:hi]), Targets: d.Targets[lo:hi], Question: d.Question[lo:hi]}
}
func batches(d dataset, maxN, maxT int) []dataset {
	var parts []dataset
	for i := 0; i < len(d.Begin)-1; {
		j := i + 1
		for j+1 < len(d.Begin) && d.Begin[j+1]-d.Begin[i] <= maxN && sort.SearchInts(d.Positions, d.Begin[j+1])-sort.SearchInts(d.Positions, d.Begin[i]) <= maxT {
			j++
		}
		parts = append(parts, subset(d, i, j))
		i = j
	}
	return parts
}

// Local cache only, never published. The header binds logits to the ordered
// tokens, target positions, vocabulary size and question boundaries.
func cacheKey(d dataset, v int) []byte {
	b, e := json.Marshal(d)
	check(e)
	h := sha256.Sum256(le.AppendUint32(b, uint32(v)))
	return h[:]
}
func rawFloats(x []float32) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(x))), 4*len(x))
}
func modelFor(name string) *weights {
	if name == "g448" {
		return openWeights(root, 448)
	}
	if name == "bf16" {
		return openWeights(root, 0)
	}
	for _, g := range choices {
		if name == suffix(g) {
			return quantized(canonicalPath(g), g).w
		}
	}
	return quantized(path(name+".sfm"), 0).w
}

type obsCount struct {
	n, correct, agree int
	nll, kl           float64
}

func (m *obsCount) add(x obsCount) {
	m.n += x.n
	m.correct += x.correct
	m.agree += x.agree
	m.nll += x.nll
	m.kl += x.kl
}
func (m obsCount) record(id int) string {
	require(m.n > 0 && !math.IsNaN(m.nll+m.kl) && !math.IsInf(m.nll+m.kl, 0), "invalid observations")
	return fmt.Sprintf("%d,%d,%.12g,%.12g,%d,%d\n", id, m.n, m.nll/float64(m.n), m.kl/float64(m.n), m.correct, m.agree)
}
func scoreBatches(parts []dataset, w *weights, teacherFile *os.File, baseline bool, audit *termAudit) ([]obsCount, obsCount) {
	n := parts[len(parts)-1].Question
	byQuestion := make([]obsCount, n[len(n)-1]+1)
	var total obsCount
	for i, part := range parts {
		y := w.predict(part)
		require(len(y) == w.V*len(part.Targets), "bad logits")
		var ref dist
		if baseline {
			put(teacherFile, rawFloats(y))
		} else {
			x := make([]float32, len(y))
			_, e := io.ReadFull(teacherFile, rawFloats(x))
			check(e)
			ref = teacher(x, w.V)
		}
		for j, t := range part.Targets {
			a, b := j*w.V, (j+1)*w.V
			row := y[a:b]
			var best, orig int
			var z, kl float64
			if baseline {
				best, z = normalize(row)
				orig = best
			} else {
				best, z, kl = ref.row(j, row)
				x := ref.logits[a:b]
				for k, y := range x {
					if y > x[orig] {
						orig = k
					}
				}
			}
			m := obsCount{n: 1, nll: z - float64(row[t]), kl: kl}
			if best == t {
				m.correct = 1
			}
			if best == orig {
				m.agree = 1
			}
			total.add(m)
			byQuestion[part.Question[j]].add(m)
			if audit != nil {
				audit.add(t, m)
			}
		}
		if len(parts) > 1 {
			fmt.Printf("batch %d/%d targets_done=%d\n", i+1, len(parts), total.n)
		}
	}
	return byQuestion, total
}

func eval(args []string) {
	require(len(args) == 2, "mix eval dev|test model")
	start := time.Now()
	split, name := args[0], args[1]
	var d dataset
	switch split {
	case "dev":
		d = data("check.tsv")
	case "test":
		d = finalData()
	default:
		panic("split")
	}
	check(os.MkdirAll(path(split), 0755))
	w := modelFor(name)
	defer w.file.Close()
	stat, e := w.file.Stat()
	check(e)
	parts := []dataset{d}
	if split == "test" {
		parts = batches(d, 1250, 640)
		w, _ = resident(w)
	}
	w.attention = w.fast
	refFile := path(split, "teacher.f32")
	key := cacheKey(d, w.V)
	ref := name == "bf16"
	var f *os.File
	if ref {
		f, e = os.Create(refFile + ".part")
		check(e)
		put(f, key)
	} else {
		f, e = os.Open(refFile)
		check(e)
		require(bytes.Equal(read(f, len(key)), key), "teacher split mismatch")
	}
	var audit *termAudit
	if split == "test" {
		audit = newTermAudit(data("pairs.tsv"))
	}
	byQ, total := scoreBatches(parts, w, f, ref, audit)
	if audit != nil {
		audit.save(name, total)
	}
	require(total.n == len(d.Targets), "incomplete score")
	st, e := f.Stat()
	check(e)
	require(st.Size() == int64(len(key)+len(d.Targets)*4*w.V), "teacher length")
	check(f.Close())
	if ref {
		check(os.Rename(refFile+".part", refFile))
	}
	var buf bytes.Buffer
	fmt.Fprintln(&buf, "question,targets,nll,kl,correct,agree")
	buf.WriteString(total.record(0))
	for i, m := range byQ {
		if m.n > 0 {
			buf.WriteString(m.record(i))
		}
	}
	file := path(split, name+".csv")
	check(os.WriteFile(file+".part", buf.Bytes(), 0644))
	check(os.Rename(file+".part", file))
	fmt.Printf("split=%s name=%s bytes=%d targets=%d nll=%.9f kl=%.9f correct=%d agree=%d seconds=%.3f\n", split, name, stat.Size(), total.n, total.nll/float64(total.n), total.kl/float64(total.n), total.correct, total.agree, time.Since(start).Seconds())
}
func init() { actions["eval"] = eval }
