//go:build sarafm

package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
)

var le = binary.LittleEndian

const tileSize = 4096
const source = "model-00001-of-00001.safetensors"

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func require(ok bool, msg string, args ...any) {
	if !ok {
		panic(fmt.Sprintf(msg, args...))
	}
}
func put(w io.Writer, b []byte) { _, err := w.Write(b); check(err) }
func read(r io.Reader, n int) []byte {
	b := make([]byte, n)
	_, e := io.ReadFull(r, b)
	check(e)
	return b
}
func bf(x uint16) float32 { return math.Float32frombits(uint32(x) << 16) }

type tensor struct {
	Name  string
	Dtype string `json:"dtype"`
	Shape []int  `json:"shape"`
	Span  []int  `json:"data_offsets"`
}
type model struct {
	file    *os.File
	header  []byte
	tensors []tensor
}
type tile struct{ row, col, m, k int }

func (t tensor) tiles(yield func(tile) bool) {
	if len(t.Shape) == 1 {
		yield(tile{0, 0, 1, t.Shape[0]})
		return
	}
	m, k := t.Shape[0], t.Shape[1]
	for i := 0; i < m; i += tileSize {
		for j := 0; j < k; j += tileSize {
			if !yield(tile{i, j, min(m-i, tileSize), min(k-j, tileSize)}) {
				return
			}
		}
	}
}
func parse(header []byte) []tensor {
	var entries map[string]json.RawMessage
	check(json.Unmarshal(header, &entries))
	delete(entries, "__metadata__")
	var ts []tensor
	for name, info := range entries {
		var t tensor
		check(json.Unmarshal(info, &t))
		t.Name = name
		require(t.Dtype == "BF16" && len(t.Span) == 2 && (len(t.Shape) == 1 || len(t.Shape) == 2), "unexpected tensor %s", name)
		n := 1
		for _, dim := range t.Shape {
			require(dim >= 1 && dim <= 1048576, "bad shape")
			n *= dim
		}
		if len(t.Shape) == 2 {
			require(t.Shape[0]%2 == 0 && t.Shape[1]%32 == 0, "unsupported shape %s", name)
		}
		require(t.Span[0] >= 0 && t.Span[1]-t.Span[0] == 2*n, "bad tensor span %s", name)
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Span[0] < ts[j].Span[0] })
	end := 0
	for _, t := range ts {
		require(t.Span[0] == end, "unexpected offset %s", t.Name)
		end = t.Span[1]
	}
	require(end > 0, "no tensors")
	return ts
}
func openModel(dir string) *model {
	f, e := os.Open(filepath.Join(dir, source))
	check(e)
	n := le.Uint64(read(f, 8))
	require(n < 1<<24, "bad header")
	h := read(f, int(n))
	ts := parse(h)
	st, e := f.Stat()
	check(e)
	require(st.Size() == 8+int64(n)+int64(ts[len(ts)-1].Span[1]), "length mismatch")
	return &model{f, h, ts}
}
func (m *model) load(t tensor) []byte {
	b := make([]byte, t.Span[1]-t.Span[0])
	_, err := m.file.ReadAt(b, int64(8+len(m.header)+t.Span[0]))
	check(err)
	return b
}
func (a tile) weights(raw []byte, cols int) []float32 {
	w := make([]float32, a.m*a.k)
	for i := 0; i < a.m; i++ {
		p := raw[2*((a.row+i)*cols+a.col):]
		for j := 0; j < a.k; j++ {
			w[i*a.k+j] = bf(le.Uint16(p[j*2:]))
		}
	}
	return w
}

// Q4Pair32 interleaves two rows in 8-value chunks. Bias 8 makes zero 0x8.
func pairIndex(r, j, k int) int   { return (r&^1)*k + 2*(j&^7) + (r&1)*8 + (j & 7) }
func nibble(b []byte, i int) byte { return b[i/2] >> (4 * (i & 1)) & 15 }
