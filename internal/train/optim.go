package train

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
)

type optimizer struct {
	m             *model
	first, second map[string][]float32
	step          int
}

func newOptimizer(m *model) *optimizer {
	o := &optimizer{m: m, first: map[string][]float32{}, second: map[string][]float32{}}
	for k, v := range m.w {
		o.first[k] = make([]float32, len(v.x))
		o.second[k] = make([]float32, len(v.x))
	}
	return o
}

func (o *optimizer) update(n, age int, lr float64, clip bool) error {
	if n <= 0 {
		return fmt.Errorf("no supervised tokens")
	}
	var ss float64
	for _, k := range o.m.names {
		for _, v := range o.m.w[k].g {
			ss += float64(v) * float64(v)
		}
	}
	if math.IsNaN(ss) || math.IsInf(ss, 0) {
		return fmt.Errorf("non-finite gradient")
	}
	scale := 1 / float64(n)
	if clip && math.Sqrt(ss) > float64(n) {
		scale = 1 / math.Sqrt(ss)
	}
	// Match the historical uncorrected AdamW update. Weight decay is decoupled.
	for _, k := range o.m.names {
		a := o.m.w[k]
		u, v := o.first[k], o.second[k]
		if age == 0 {
			clear(u)
			clear(v)
		}
		for i, x := range a.x {
			g := a.g[i] * float32(scale)
			u[i] = .9*u[i] + .1*g
			v[i] = .999*v[i] + .001*g*g
			a.x[i] = x*float32(1-.01*lr) - float32(lr)*u[i]/(float32(math.Sqrt(float64(v[i])))+1e-8)
		}
	}
	o.step++
	return nil
}

func atomic(path string, fn func(*bufio.Writer) error) error {
	if e := os.MkdirAll(filepath.Dir(path), 0755); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".train-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	b := bufio.NewWriterSize(f, 256*1024)
	e = fn(b)
	if e == nil {
		e = b.Flush()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

var le = binary.LittleEndian

func writeFloats(b *bufio.Writer, x []float32) error {
	var buf [8192]byte
	for chunk := range slices.Chunk(x, len(buf)/4) {
		for i, v := range chunk {
			bits := math.Float32bits(v)
			if bits&0x7f800000 == 0x7f800000 {
				return fmt.Errorf("nonfinite state")
			}
			le.PutUint32(buf[i*4:], bits)
		}
		if _, e := b.Write(buf[:len(chunk)*4]); e != nil {
			return e
		}
	}
	return nil
}

// Keep optimizer state out of the inference artifact.
func (m *model) export(path string) error {
	return atomic(path, func(b *bufio.Writer) error {
		header := map[string]any{}
		off := 0
		for _, k := range m.names {
			end := off + 4*len(m.w[k].x)
			header[k] = map[string]any{"dtype": "F32", "shape": m.shapes[k], "data_offsets": [2]int{off, end}}
			off = end
		}
		h, e := json.Marshal(header)
		if e != nil {
			return e
		}
		for len(h)%8 != 0 {
			h = append(h, ' ')
		}
		if e = binary.Write(b, le, uint64(len(h))); e != nil {
			return e
		}
		if _, e = b.Write(h); e != nil {
			return e
		}
		for _, k := range m.names {
			if e = writeFloats(b, m.w[k].x); e != nil {
				return e
			}
		}
		return nil
	})
}

type checkpoint struct {
	Magic       [8]byte
	Fingerprint [32]byte
	Step        uint64
}

func (o *optimizer) state(path string, id [32]byte, load bool) error {
	h := checkpoint{[8]byte{'P', 'I', 'A', 'D', 'A', 'M', 2, 0}, id, uint64(o.step)}
	if !load {
		return atomic(path, func(b *bufio.Writer) error {
			if e := binary.Write(b, le, h); e != nil {
				return e
			}
			for _, k := range o.m.names {
				for _, x := range [][]float32{o.m.w[k].x, o.first[k], o.second[k]} {
					if e := writeFloats(b, x); e != nil {
						return e
					}
				}
			}
			return nil
		})
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	stat, e := f.Stat()
	if e != nil {
		return e
	}
	var got checkpoint
	if e = binary.Read(f, le, &got); e != nil {
		return e
	}
	if got.Magic != h.Magic || got.Fingerprint != id || got.Step > 1e7 || stat.Size() != int64(binary.Size(h)+12*o.m.count()) {
		return fmt.Errorf("incompatible checkpoint, dataset or training options")
	}
	b := bufio.NewReaderSize(f, 256*1024)
	for _, k := range o.m.names {
		for j, x := range [][]float32{o.m.w[k].x, o.first[k], o.second[k]} {
			for chunk := range slices.Chunk(x, 4096) {
				if e = binary.Read(b, le, chunk); e != nil {
					return e
				}
			}
			for _, v := range x {
				if math.Float32bits(v)&0x7f800000 == 0x7f800000 || j == 2 && v < 0 {
					return fmt.Errorf("invalid state in %s", k)
				}
			}
		}
	}
	o.step = int(got.Step)
	return nil
}
