//go:build sarafm

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type architecture struct {
	D      int     `json:"hidden_size"`
	F      int     `json:"intermediate_size"`
	H      int     `json:"num_attention_heads"`
	KV     int     `json:"num_key_value_heads"`
	Head   int     `json:"head_dim"`
	Layers int     `json:"num_hidden_layers"`
	V      int     `json:"vocab_size"`
	Eps    float64 `json:"rms_norm_eps"`
	Theta  float64 `json:"rope_theta"`
}
type record struct {
	t   tensor
	pos int64
}
type weights struct {
	architecture
	file  *os.File
	index map[string]record
	group int // zero for BF16
	// Optional in-memory or mixed-granularity tensor source.
	source    func(string, int, int, func(tile, []float32))
	attention func([]int, []float32, []float32, []float32) []float32
}

func openWeights(dir string, g int) *weights {
	w := &weights{index: make(map[string]record), group: g}
	conf, e := os.ReadFile(filepath.Join(dir, "config.json"))
	check(e)
	check(json.Unmarshal(conf, &w.architecture))
	require(w.D == w.Head*w.H && w.H%w.KV == 0 && w.Layers == 24 && w.V == 102400 && w.Theta == 500000 && w.Eps == 1e-5, "architecture")
	if g == 0 {
		s := openModel(dir)
		w.file = s.file
		for _, t := range s.tensors {
			w.index[t.Name] = record{t, int64(8 + len(s.header) + t.Span[0])}
		}
		return w
	}
	id, path := ans, pathFor(dir, ans)
	switch g {
	case 32:
	case -1:
		id, path = rowANS, pathFor(dir, rowANS)
	default:
		id = -1
		for i, v := range widths {
			if v == g {
				id = len(codecs) + i
			}
		}
		require(id >= 0, "missing group %d", g)
		path = sweepPath(dir, g)
	}
	f, e := os.Open(path)
	check(e)
	w.file = f
	hdr := read(f, 9)
	require(bytes.Equal(hdr[:4], []byte(magic)) && int(hdr[4]) == id, "wrong codec")
	n := int(le.Uint32(hdr[5:]))
	require(n < 1<<24, "model header")
	h := read(f, n)
	pos := int64(9 + n)
	for _, t := range parse(h) {
		w.index[t.Name] = record{t, pos}
		for a := range t.tiles {
			w.frameSize(&pos, a)
		}
	}
	st, e := f.Stat()
	check(e)
	require(pos == st.Size(), "bad file length")
	return w
}
func (w *weights) frameSize(pos *int64, a tile) int {
	var b [4]byte
	_, e := w.file.ReadAt(b[:], *pos)
	check(e)
	n := int(le.Uint32(b[:]))
	require(n > 0 && n <= 3*a.m*a.k+4096, "frame length")
	*pos += int64(4 + n)
	return n
}
func (w *weights) chunks(key string, m, k int, fn func(tile, []float32)) {
	if w.source != nil {
		w.source(key, m, k, fn)
		return
	}
	r, ok := w.index[key+".weight"]
	require(ok, "missing tensor %s", key)
	t := r.t
	require((len(t.Shape) == 2 && t.Shape[0] == m && t.Shape[1] == k) || (len(t.Shape) == 1 && t.Shape[0] == k && m == 1), "shape %s", key)
	if w.group == 0 {
		raw := make([]byte, t.Span[1]-t.Span[0])
		_, err := w.file.ReadAt(raw, r.pos)
		check(err)
		for a := range t.tiles {
			fn(a, a.weights(raw, k))
		}
		return
	}
	for a := range t.tiles {
		start := r.pos + 4
		n := w.frameSize(&r.pos, a)
		b := make([]byte, n)
		_, e := w.file.ReadAt(b, start)
		check(e)
		if len(t.Shape) == 1 {
			fn(a, a.weights(b, k))
			continue
		}
		g := w.group
		if g < 0 {
			g = a.k
		}
		q := unentropy(b, a.m, a.k, g)
		fn(a, q.floats())
	}
}
func (q logical) floats() []float32 {
	out := make([]float32, len(q.codes))
	stride := (q.k + q.width - 1) / q.width
	for i := range q.m {
		for j := 0; j < q.k; j += q.width {
			sc := scale(q.peaks[i*stride+j/q.width])
			off := i*q.k + j
			for l := range min(q.width, q.k-j) {
				out[off+l] = sc * float32(int(q.codes[off+l])-8)
			}
		}
	}
	return out
}
func (w *weights) linear(key string, x []float32, k, m int) []float32 {
	n := len(x) / k
	require(len(x) == n*k, "invalid input %s", key)
	y := make([]float32, n*m)
	w.chunks(key, m, k, func(a tile, block []float32) { gemm(a, x, block, y, n, k, m) })
	return y
}
func (w *weights) embeddings(ids []int) []float32 {
	x := make([]float32, len(ids)*w.D)
	w.chunks("model.embed_tokens", w.V, w.D, func(a tile, block []float32) {
		for i, id := range ids {
			if id < a.row || id >= a.row+a.m {
				continue
			}
			src := (id - a.row) * a.k
			copy(x[i*w.D+a.col:], block[src:src+a.k])
		}
	})
	return x
}
func suffix(g int) string {
	switch g {
	case 0:
		return "bf16"
	case -1:
		return "row"
	}
	return fmt.Sprintf("g%d", g)
}
