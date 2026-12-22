package prepare

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

const wm4Group = 32

// WM4 starts with the distributed INT8 weights. Each group of 32 coefficients
// uses one integer multiplier in addition to the existing FP32 row scale.
// The result expands exactly to int8, so the original dot product is reusable.
type WM4 struct {
	layout layout
	raw    []byte
	fields []wm4Field
}

type wm4Field struct {
	field
	data, step, codes []byte
	ffn               bool
	layer             int
	down              bool
}

func int8Size(f field) int {
	if f.quant {
		return f.size() + 4*f.shape[0]
	}
	return f.size() * 4
}

// Fold the replicated FFN directly from INT8. For down, add columns
// belonging to the same source unit in the original row's common scale.
func foldINT8(src []byte, m layout) []byte {
	var dst []byte
	for _, f := range m.fields() {
		b := src[:int8Size(f)]
		src = src[len(b):]
		switch {
		case strings.HasSuffix(f.name, ".gate.weight"), strings.HasSuffix(f.name, ".up.weight"):
			dst = append(dst, b[:m.d*m.d]...)
			dst = append(dst, b[f.size():f.size()+4*m.d]...)
		case strings.HasSuffix(f.name, ".down.weight"):
			a := make([]float32, m.d*m.d)
			for r := range m.d {
				scale := math.Float32frombits(le.Uint32(b[f.size()+4*r:]))
				row := a[r*m.d : (r+1)*m.d]
				for i, x := range b[r*m.f : (r+1)*m.f] {
					row[i%m.d] += float32(int8(x)) * scale
				}
			}
			dst = matrix(dst, a, m.d)
		default:
			dst = append(dst, b...)
		}
	}
	return dst
}

type quantTable struct {
	cost [19][256]int
	code [19][256]byte
}

func newQuantTable() *quantTable {
	t := new(quantTable)
	for step := 1; step <= 18; step++ {
		for b := range 256 {
			x := int(int8(b))
			q := min(7, (max(x, -x)+step/2)/step)
			if x < 0 {
				q = -q
			}
			diff := x - q*step
			t.cost[step][b] = diff * diff
			t.code[step][b] = byte(int8(q)) & 15
		}
	}
	return t
}

func (t *quantTable) group(src, dst []byte) byte {
	best, step := math.MaxInt, 1
	for s := 1; s <= 18; s++ {
		cost := 0
		for _, x := range src {
			cost += t.cost[s][x]
		}
		if cost < best {
			best, step = cost, s
		}
	}
	for j, x := range src {
		dst[j] = t.code[step][x]
	}
	return byte(step)
}

func NewWM4(src []byte, folded bool) (*WM4, error) {
	m := models["hundred"]
	n := 0
	for _, f := range m.fields() {
		n += int8Size(f)
	}
	if len(src) != n {
		return nil, fmt.Errorf("expected %d bytes of INT8 weights, got %d", n, len(src))
	}
	if folded {
		src = foldINT8(src, m)
		m = models["merged"]
	}
	w := &WM4{layout: m, raw: src}
	return w, nil
}

// INT8 returns the unmodified or folded model used for calibration.
func (w *WM4) INT8() []byte { return w.raw }

func (w *WM4) quantize() {
	if w.fields != nil {
		return
	}
	table := newQuantTable()
	raw := w.raw
	for _, f := range w.layout.fields() {
		size := int8Size(f)
		m := wm4Field{field: f, data: raw[:size]}
		raw = raw[size:]
		if f.quant {
			m.step = make([]byte, f.size()/wm4Group)
			m.codes = make([]byte, f.size())
			for i := range m.step {
				j := i * wm4Group
				m.step[i] = table.group(m.data[j:j+wm4Group], m.codes[j:j+wm4Group])
			}
			var name string
			if parts := strings.Split(f.name, "."); len(parts) == 4 && parts[0] == "layers" {
				m.layer = int(parts[1][0] - '0')
				name = parts[2]
			}
			m.down = name == "down"
			m.ffn = m.down || name == "up" || name == "gate"
		}
		w.fields = append(w.fields, m)
	}
}

type WM4Stats struct {
	FFN, Zeros, Removed, MaskBytes, StepBytes, ScaleBytes, FPBytes, CodeBytes int
}

// A sparse row retains the existing zeros. Rank only *nonzero* entries so
// random and score-based pruning remove exactly the same number per row.
type rankedWeight struct {
	score float64
	col   int
}

func pruneRow(src, codes []byte, keep []rankedWeight, sparsity int, energy []float64, rng *rand.Rand) int {
	ranks := keep[:0]
	for i, q := range codes {
		if q == 0 {
			continue
		}
		s := math.Abs(float64(int8(src[i])))
		if energy != nil {
			s *= energy[i]
		}
		ranks = append(ranks, rankedWeight{s, i})
	}
	remove := len(ranks) - len(codes)*(8-sparsity)/8
	if remove <= 0 {
		return 0
	}
	if rng != nil {
		for i := range remove {
			j := i + rng.IntN(len(ranks)-i)
			ranks[i], ranks[j] = ranks[j], ranks[i]
		}
	} else {
		slices.SortFunc(ranks, func(a, b rankedWeight) int {
			if c := cmp.Compare(a.score, b.score); c != 0 {
				return c
			}
			return a.col - b.col
		})
	}
	for _, r := range ranks[:remove] {
		codes[r.col] = 0
	}
	return remove
}

func (w *WM4) readEnergy(raw []byte) ([]float64, error) {
	n := 5 * (w.layout.d + w.layout.f)
	if len(raw) != 8*n {
		return nil, fmt.Errorf("expected %d FFN calibration entries", n)
	}
	out := make([]float64, n)
	for i := range out {
		v := math.Float64frombits(le.Uint64(raw[8*i:]))
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("bad activation energy %d", i)
		}
		out[i] = math.Sqrt(v)
	}
	return out, nil
}

// Pack returns an on-device file and an independent dense INT8 image of
// the chosen coefficients, for fast scoring and byte-for-byte verification.
// D is dense, Z encodes only natural zeros. M, W and R prune by magnitude,
// input-weighted magnitude and random choice respectively. Target is in eighths.
func (w *WM4) Pack(method byte, target int, seed uint64, calibration []byte) (packed, expanded []byte, st WM4Stats, err error) {
	if !strings.ContainsRune("DZMWR", rune(method)) || target < 0 || target > 8 || (target == 0) != (method == 'D' || method == 'Z') {
		err = fmt.Errorf("invalid WM4 selection %c %d/8", method, target)
		return
	}
	var energy []float64
	var rng *rand.Rand
	if method == 'W' {
		energy, err = w.readEnergy(calibration)
		if err != nil {
			return
		}
	} else if method == 'R' {
		rng = rand.New(rand.NewPCG(seed, 0))
	}
	w.quantize()
	d, f := w.layout.d, w.layout.f
	packed = make([]byte, 0, len(w.raw)*3/5)
	packed = append(packed, 'W', 'M', '4', 1)
	packed = le.AppendUint32(packed, uint32(f))
	expanded = make([]byte, 0, len(w.raw))
	ranks := make([]rankedWeight, max(f, d))
	for _, m := range w.fields {
		if !m.quant {
			st.FPBytes += len(m.data)
			packed = append(packed, m.data...)
			expanded = append(expanded, m.data...)
			continue
		}
		n, cols := m.size(), m.shape[1]
		q := m.codes
		sparse := method != 'D' && m.ffn
		if sparse && target != 0 {
			q = slices.Clone(q)
			var norms []float64
			if energy != nil {
				offset := m.layer * (d + f)
				if m.down {
					offset += d
				}
				norms = energy[offset : offset+cols]
			}
			for i := 0; i < n; i += cols {
				st.Removed += pruneRow(m.data[i:i+cols], q[i:i+cols], ranks, target, norms, rng)
			}
		}
		// Row scales, stored coefficient count (bit 31 marks a bitmap), steps,
		// optional presence bits, low-nibble-first values and 4-byte alignment.
		scales := m.data[n:]
		st.ScaleBytes += len(scales)
		st.StepBytes += len(m.step)
		packed = append(packed, scales...)
		header := len(packed)
		packed = le.AppendUint32(packed, 0)
		packed = append(packed, m.step...)
		var mask []byte
		var flags uint32
		if sparse {
			flags = 1 << 31
			st.MaskBytes += n / 8
			packed = append(packed, make([]byte, n/8)...)
		}
		var nonzero, stored int
		// Reserve enough room before writing presence bits: no slice may move
		// while we still hold a reference to the mask.
		start := len(packed)
		packed = append(packed, make([]byte, n/2)...)
		if sparse {
			mask = packed[start-n/8 : start]
		}
		for j, c := range q {
			signed := int8(c<<4) >> 4
			expanded = append(expanded, byte(signed*int8(m.step[j/wm4Group])))
			if c != 0 {
				nonzero++
			}
			if sparse {
				if c == 0 {
					continue
				}
				mask[j/8] |= 1 << uint(j%8)
			}
			packed[start+stored/2] |= c << uint(4*(stored%2))
			stored++
		}
		if m.ffn {
			st.FFN += n
			st.Zeros += n - nonzero
		}
		le.PutUint32(packed[header:], flags|uint32(stored))
		count := (stored + 1) / 2
		st.CodeBytes += count
		packed = packed[:start+count]
		for len(packed)%4 != 0 {
			packed = append(packed, 0)
		}
		expanded = append(expanded, scales...)
	}
	return
}
