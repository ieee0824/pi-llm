// Package qwen defines the QW41 interchange format for the Pi and NUC.
// The Pi API keeps its original fixed 0.5B shape. A Profile selects either
// of two checked layouts for the NUC, never dimensions supplied by a file.
package qwen

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

const (
	D            = 896
	H            = 64
	KV           = 128
	F            = 4864
	L            = 24
	V            = 151936
	CTX          = 4096
	G            = 32
	Header       = 64
	Weights      = V*D + L*((D+2*KV)*D+D*D+3*D*F)
	Vectors      = D + L*(3*D+2*KV)
	Size         = Header + Weights/2 + Weights/G*4 + Vectors*4
	SourceSHA    = "f9523886352217ded3aeeef552b381af79d568c6d49a4b9e423288cea56b0a44"
	Source15SHA  = "c1b9b30e907950516ba3c646bdf570d8084c25a6410a0cdca80cf04b11bc13a8"
	TokenizerSHA = "c0382117ea329cdf097041132f6d735924b697924d6f6fc3945713e96ce87539"
	// Keep the existing RAM loader envelope. QW41 denotes a distinct, fixed
	// layout. No Sarashina frame decoder is involved.
	Magic = "SFM2\x64QW41"
	Emb   = "model.embed_tokens.weight"
	Final = "model.norm.weight"
)

var LE = binary.LittleEndian

type Profile uint8

const (
	Coder05 Profile = iota
	Coder15
)

type Dimensions struct {
	D, H, KV, F, L int
}

func (p Profile) Dimensions() Dimensions {
	switch p {
	case Coder05:
		return Dimensions{D, H, KV, F, L}
	case Coder15:
		return Dimensions{1536, 128, 256, 8960, 28}
	default:
		panic("unknown Qwen profile")
	}
}

func (p Profile) Weights() int {
	a := p.Dimensions()
	return V*a.D + a.L*((a.D+2*a.KV)*a.D+a.D*a.D+3*a.D*a.F)
}

func (p Profile) Size() int {
	a := p.Dimensions()
	vectors := a.D + a.L*(3*a.D+2*a.KV)
	return Header + p.Weights()/2 + p.Weights()/G*4 + vectors*4
}

func (p Profile) CompactSize() int { return p.Size() - p.Weights()/G*2 }

type Tensor struct {
	Key         string
	Rows, Cols  int // Cols == 0 for unquantized vectors
	Off, Scales int
}

func Layer(l int, suffix string) string { return fmt.Sprintf("model.layers.%d.%s", l, suffix) }

func Layout() []Tensor { return Coder05.Layout() }

// Adjacent Q,K,V share a single projection and a single bias on the Pi and NUC.
func (p Profile) Layout() []Tensor {
	dim := p.Dimensions()
	d, kv, f, layers := dim.D, dim.KV, dim.F, dim.L
	off := Header
	var a []Tensor
	add := func(key string, r, c int) {
		if off%64 != 0 {
			panic("unaligned layout")
		}
		t := Tensor{key, r, c, off, 0}
		if c == 0 {
			off += 4 * r
		} else {
			off += r * c / 2
			t.Scales = off
			off += r * c / G * 4
		}
		a = append(a, t)
	}
	add(Emb, V, d)
	add(Final, d, 0)
	for l := 0; l < layers; l++ {
		b := func(s string) string { return Layer(l, s) }
		add(b("input_layernorm.weight"), d, 0)
		add(b("post_attention_layernorm.weight"), d, 0)
		add(b("self_attn.q_proj.bias"), d, 0)
		add(b("self_attn.k_proj.bias"), kv, 0)
		add(b("self_attn.v_proj.bias"), kv, 0)
		// Three code planes followed by three scale planes.
		q, k, v := len(a), len(a)+1, len(a)+2
		add(b("self_attn.q_proj.weight"), d, d)
		add(b("self_attn.k_proj.weight"), kv, d)
		add(b("self_attn.v_proj.weight"), kv, d)
		a[k].Off = a[q].Off + d*d/2
		a[v].Off = a[k].Off + kv*d/2
		a[q].Scales = a[v].Off + kv*d/2
		a[k].Scales = a[q].Scales + d*d/G*4
		a[v].Scales = a[k].Scales + kv*d/G*4
		add(b("self_attn.o_proj.weight"), d, d)
		add(b("mlp.gate_proj.weight"), f, d)
		add(b("mlp.up_proj.weight"), f, d)
		add(b("mlp.down_proj.weight"), d, f)
	}
	if off != p.Size() || off > 1024<<20 || (p == Coder05 && off > 296<<20) {
		panic("RAM model limit")
	}
	return a
}

func CheckFile(path, sha string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != sha {
		return nil, fmt.Errorf("%s: unexpected SHA256 for Qwen2.5-Coder-Instruct", path)
	}
	return b, nil
}

type Model map[string][]float32

func Original(dir string) (Model, error) { return Coder05.Original(dir) }

func (p Profile) Original(dir string) (Model, error) {
	sha := SourceSHA
	if p == Coder15 {
		sha = Source15SHA
	}
	b, err := CheckFile(filepath.Join(dir, "model.safetensors"), sha)
	if err != nil {
		return nil, err
	}
	var ts map[string]json.RawMessage
	n := 8 + int(LE.Uint64(b))
	if err = json.Unmarshal(b[8:n], &ts); err != nil {
		return nil, err
	}
	delete(ts, "__metadata__")
	m := Model{}
	for _, t := range p.Layout() {
		var info struct {
			Dtype   string
			Shape   []int
			Offsets [2]int `json:"data_offsets"`
		}
		if err = json.Unmarshal(ts[t.Key], &info); err != nil {
			return nil, fmt.Errorf("%s: %w", t.Key, err)
		}
		shape := []int{t.Rows}
		if t.Cols > 0 {
			shape = append(shape, t.Cols)
		}
		start, end := n+info.Offsets[0], n+info.Offsets[1]
		if info.Dtype != "BF16" || !slices.Equal(info.Shape, shape) || start < n || end > len(b) || end-start != 2*t.Rows*max(t.Cols, 1) {
			return nil, fmt.Errorf("wrong tensor %s", t.Key)
		}
		raw := b[start:end]
		x := make([]float32, len(raw)/2)
		for i := range x {
			x[i] = math.Float32frombits(uint32(LE.Uint16(raw[2*i:])) << 16)
		}
		m[t.Key] = x
		delete(ts, t.Key)
	}
	if len(ts) != 0 {
		return nil, errors.New("unexpected extra tensors")
	}
	return m, nil
}

func ArchiveHeader() []byte { return Coder05.ArchiveHeader() }

func (p Profile) ArchiveHeader() []byte {
	a := p.Dimensions()
	b := make([]byte, Header)
	copy(b, Magic)
	for i, x := range []int{p.Size(), a.D, a.KV, a.F, a.L, a.H, V, G, CTX} {
		LE.PutUint32(b[12+i*4:], uint32(x))
	}
	return b
}

// Expansion used only for the Mac reference. Traverse the VC4 planes in
// column order, independent of the row-oriented packer's loop.
func Expand(b []byte) (Model, error) { return Coder05.Expand(b) }

func (p Profile) Expand(b []byte) (Model, error) {
	if len(b) != p.Size() || !slices.Equal(b[:Header], p.ArchiveHeader()) {
		return nil, errors.New("bad QW41 header")
	}
	m := make(Model)
	for _, t := range p.Layout() {
		r, c := t.Rows, t.Cols
		x := make([]float32, r*max(c, 1))
		m[t.Key] = x
		if c == 0 {
			for i := range x {
				x[i] = math.Float32frombits(LE.Uint32(b[t.Off+4*i:]))
			}
			continue
		}
		p := t.Off
		for row := 0; row < r; row += 16 {
			for col := 0; col < c; col += 8 {
				for lane := 0; lane < 16; lane++ {
					i := (row+lane)*c + col
					s := math.Float32frombits(LE.Uint32(b[t.Scales+4*(i/G):]))
					for j := 0; j < 4; j++ {
						code := b[p]
						p++
						x[i+j] = s * float32(int(code&15)-8)
						x[i+j+4] = s * float32(int(code>>4)-8)
					}
				}
			}
		}
	}
	return m, nil
}
