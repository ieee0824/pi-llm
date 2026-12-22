//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const mixID = 100
const mixMagic = "SFM2"
const emb = "model.embed_tokens"
const head = "lm_head"

var roles = []string{"self_attn.q_proj", "self_attn.k_proj", "self_attn.v_proj", "self_attn.o_proj", "mlp.gate_proj", "mlp.up_proj", "mlp.down_proj"}

func layerKeys(l int) []string {
	if l == -1 {
		return []string{emb}
	}
	if l == 24 {
		return []string{head}
	}
	names := make([]string, len(roles))
	for j, name := range roles {
		names[j] = fmt.Sprintf("model.layers.%d.%s", l, name)
	}
	return names
}
func bucket(key string, j int) string { return fmt.Sprintf("%s#%02d", key, j) }

type pieceAt struct {
	a       tile
	g, size int
	pos     int64
}
type archive struct {
	hdr    []byte
	w      *weights
	frames map[string][]pieceAt
	order  []string
	bytes  int64
}

func (a *archive) close() { check(a.w.file.Close()) }
func headerBytes(raw []byte) []byte {
	p := prefix(raw, mixID)
	copy(p, []byte(mixMagic))
	return p
}
func canonicalPath(g int) string {
	switch g {
	case 32:
		return pathFor(root, ans)
	case -1:
		return pathFor(root, rowANS)
	}
	return sweepPath(root, g)
}
func quantized(path string, expected int) *archive {
	return loadArchive(path, root, expected)
}

// SFM2 carries the complete tensor index. A deployed copy never needs
// the original BF16 files. During conversion the SFM1 inputs are checked
// against the original header, and the SFM2 copy against those inputs.
func loadArchive(file, assets string, expected int) *archive {
	f, e := os.Open(file)
	check(e)
	w := &weights{file: f, index: make(map[string]record)}
	conf, err := os.ReadFile(filepath.Join(assets, "config.json"))
	check(err)
	check(json.Unmarshal(conf, &w.architecture))
	require(w.D == 1280 && w.F == 4480 && w.Layers == 24 && w.KV == 8 && w.H == 16 && w.Head == 80 && w.V == 102400 && w.Eps == 1e-5 && w.Theta == 500000, "wrong architecture")
	h := read(f, 9)
	id, n := int(h[4]), int(le.Uint32(h[5:]))
	require(n > 0 && n < 1<<24, "tensor index length")
	header := read(f, n)
	tensors := parse(header)
	for _, t := range tensors {
		w.index[t.Name] = record{t, 0}
	}
	if expected == 0 {
		require(string(h[:4]) == mixMagic && id == mixID, "mixed header")
	} else {
		model := openModel(assets)
		defer model.file.Close()
		codec := len(codecs) + slices.Index(widths, expected)
		if expected == 32 {
			codec = ans
		} else if expected < 0 {
			codec = rowANS
		}
		require(id == codec && string(h[:4]) == magic && bytes.Equal(header, model.header), "source header %s", file)
	}
	info, e := f.Stat()
	check(e)
	arch := &archive{header, w, make(map[string][]pieceAt), nil, info.Size()}
	off := int64(len(h) + len(header))
	for _, t := range tensors {
		key := strings.TrimSuffix(t.Name, ".weight")
		arch.order = append(arch.order, key)
		for a := range t.tiles {
			var b [6]byte
			n := 4
			if expected == 0 {
				n = 6
			}
			_, err := f.ReadAt(b[:n], off)
			check(err)
			size := int(le.Uint32(b[:]))
			off += int64(n)
			g := expected
			if len(t.Shape) == 1 {
				g = 0
			}
			if expected == 0 {
				g = int(int16(le.Uint16(b[4:])))
			}
			if len(t.Shape) == 1 {
				require(g == 0 && size == 2*a.k, "normalization %s", key)
			} else {
				require(slices.Contains(choices, g), "unknown group %d", g)
			}
			require(size > 0 && size <= 3*a.m*a.k+4096 && off+int64(size) <= info.Size(), "invalid frame")
			arch.frames[key] = append(arch.frames[key], pieceAt{a, g, size, off})
			off += int64(size)
		}
	}
	require(off == info.Size(), "trailing data")
	w.source = func(key string, m, k int, fn func(tile, []float32)) {
		require(len(arch.frames[key]) != 0, "missing key %s", key)
		w.validateShape(key, m, k)
		for _, s := range arch.frames[key] {
			fn(s.a, arch.load(s))
		}
	}
	return arch
}
func (w *weights) validateShape(key string, m, k int) {
	t := w.index[key+".weight"].t
	require((len(t.Shape) == 1 && m == 1 && t.Shape[0] == k) || (len(t.Shape) == 2 && t.Shape[0] == m && t.Shape[1] == k), "bad shape %s", key)
}
func (a *archive) read(s pieceAt) []byte {
	b := make([]byte, s.size)
	_, err := a.w.file.ReadAt(b, s.pos)
	check(err)
	return b
}
func (a *archive) load(s pieceAt) []float32 {
	b := a.read(s)
	if s.g == 0 {
		return s.a.weights(b, s.a.k)
	}
	g := s.g
	if g < 0 {
		g = s.a.k
	}
	return unentropy(b, s.a.m, s.a.k, g).floats()
}

type library map[int]*archive

func sources() library {
	lib := make(library)
	for _, g := range choices {
		lib[g] = quantized(canonicalPath(g), g)
	}
	return lib
}
func (l library) close() {
	for _, a := range l {
		a.close()
	}
}

type plan map[string]int

func (p plan) width(key string, i int) int {
	if g, ok := p[bucket(key, i)]; ok {
		return g
	}
	if g, ok := p[key]; ok {
		return g
	}
	return p["*"]
}
func (l library) cost(key string, j, g int) int {
	amount := 0
	for i, s := range l[g].frames[key] {
		if j < 0 || i == j {
			amount += s.size
		}
	}
	require(amount > 0, "no frame for %s", key)
	return amount
}
func (l library) size(p plan) int {
	b := l[512]
	size := len(headerBytes(b.hdr))
	for _, key := range b.order {
		for i, s := range b.frames[key] {
			size += 6
			if s.g == 0 {
				size += s.size
			} else {
				size += l.cost(key, i, p.width(key, i))
			}
		}
	}
	return size
}
func (l library) write(file string, p plan) string {
	require(l.size(p) <= budget, "excess size %s", file)
	b := l[512]
	tmp := file + ".part"
	check(os.MkdirAll(filepath.Dir(file), 0755))
	f, err := os.Create(tmp)
	check(err)
	put(f, headerBytes(b.hdr))
	for _, key := range b.order {
		for i, base := range b.frames[key] {
			g := p.width(key, i)
			if base.g == 0 {
				g = 512
			}
			src := l[g]
			s := src.frames[key][i]
			h := le.AppendUint32(nil, uint32(s.size))
			h = le.AppendUint16(h, uint16(int16(s.g)))
			put(f, h)
			put(f, src.read(s))
		}
	}
	check(f.Close())
	ref := quantized(tmp, 0)
	defer ref.close()
	require(bytes.Equal(ref.hdr, b.hdr), "mismatched source metadata")
	require(ref.bytes == int64(l.size(p)), "measured length mismatch %d %d", ref.bytes, l.size(p))
	// Compare every frame with its previously round-tripped source file.
	for _, key := range b.order {
		for i, r := range ref.frames[key] {
			g := p.width(key, i)
			if b.frames[key][i].g == 0 {
				g = 512
			}
			src := l[g]
			s := src.frames[key][i]
			require(r.g == s.g && r.a == s.a && bytes.Equal(ref.read(r), src.read(s)), "changed %s frame %d", key, i)
		}
	}
	h := sha256.New()
	_, err = ref.w.file.Seek(0, io.SeekStart)
	check(err)
	_, err = io.Copy(h, ref.w.file)
	check(err)
	check(os.Rename(tmp, file))
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Use this expanded cache only while probing many interventions. The memory
// benchmark and the final evaluation use independently reopened archives.
type region struct {
	a    tile
	data []float32
}
type cache map[string][]region

func (c cache) source(key string, m, k int, f func(tile, []float32)) {
	entries := c[key]
	if len(entries) == 0 {
		panic(key)
	}
	for _, ch := range entries {
		f(ch.a, ch.data)
	}
}
func (c cache) capture(w *weights, key string) {
	t := w.index[key+".weight"].t
	m, k := 1, t.Shape[0]
	if len(t.Shape) == 2 {
		m, k = t.Shape[0], t.Shape[1]
	}
	var x []region
	w.chunks(key, m, k, func(a tile, data []float32) { x = append(x, region{a, data}) })
	c[key] = x
}
func resident(w *weights) (*weights, cache) {
	c := make(cache)
	for key := range w.index {
		c.capture(w, strings.TrimSuffix(key, ".weight"))
	}
	r := *w
	r.source = c.source
	return &r, c
}
