package prepare

import (
	"bytes"
	"fmt"
	"strings"
)

// Specialized single-vector application of FMatrix Patch. Parent rows
// follow the known widening map. Only the 32-term dot is shared: unlike
// the integer codes, row scales and group steps can differ even on copies.
type WM4Cost struct {
	DenseTerms, OriginalTerms, Terms, SignOnly, Groups int
	Modes                                              [6]int
}

func parentRows(f field, shared bool) int {
	rows := f.shape[0]
	if !shared {
		return rows
	}
	switch {
	case strings.HasSuffix(f.name, ".up.weight"), strings.HasSuffix(f.name, ".gate.weight"):
		return models["base"].f
	case strings.Contains(f.name, ".proj."):
		return models["base"].d / 2
	default:
		return models["base"].d
	}
}

func signedCode(c byte) int { return int(int8(c<<4) >> 4) }

type block4 struct {
	mode, count, width int
	mask               uint32
	values             [32]byte
}

func (b *block4) size() int {
	if b.mode == 0 {
		return 16
	}
	if b.mode == 2 {
		return 0
	}
	return 4 + (b.count*b.width+7)/8
}

func selectBlock(codes, parent []byte) block4 {
	var sparse, patch block4
	sparse.mode, sparse.width = 1, 4
	maxDelta := 0
	for i, c := range codes {
		if c != 0 {
			sparse.mask |= 1 << i
			sparse.values[sparse.count] = c
			sparse.count++
		}
		if parent != nil && c != parent[i] {
			d := signedCode(c) - signedCode(parent[i])
			patch.mask |= 1 << i
			maxDelta = max(maxDelta, d, -d)
			patch.values[patch.count] = byte(int8(d))
			patch.count++
		}
	}
	best := block4{count: 32, width: 4}
	copy(best.values[:], codes)
	if sparse.size() <= best.size() {
		best = sparse
	}
	if parent == nil || maxDelta > 7 {
		return best
	}
	switch maxDelta {
	case 0:
		return block4{mode: 2}
	case 1:
		patch.mode, patch.width = 3, 1
	case 2:
		patch.mode, patch.width = 4, 2
	default:
		patch.mode, patch.width = 5, 4
	}
	if patch.size() > best.size() || (patch.size() == best.size() && patch.count >= best.count) {
		return best
	}
	for i, c := range patch.values[:patch.count] {
		if patch.width == 4 {
			patch.values[i] = c & 15
			continue
		}
		d := int(int8(c))
		v := (max(d, -d) - 1) * 2
		if d < 0 {
			v++
		}
		patch.values[i] = byte(v)
	}
	return patch
}

func (b *block4) append(dst []byte, step byte, st *WM4Cost) []byte {
	st.Modes[b.mode]++
	st.Terms += b.count
	if b.mode == 3 {
		st.SignOnly += b.count
	}
	dst = append(dst, byte(b.mode<<5)|step)
	if b.mode == 2 {
		return dst
	}
	if b.mode != 0 {
		dst = le.AppendUint32(dst, b.mask)
	}
	var code byte
	pos := 0
	for _, c := range b.values[:b.count] {
		code |= c << pos
		pos += b.width
		if pos == 8 {
			dst = append(dst, code)
			pos = 0
			code = 0
		}
	}
	if pos > 0 {
		dst = append(dst, code)
	}
	return dst
}

// RepackWM4 rearranges an existing dense/bitmap WM4 file. It never prunes
// weights or estimates new scales. The embedding stays directly addressable.
func RepackWM4(src []byte, format string) ([]byte, WM4Cost, error) {
	var st WM4Cost
	if format != "block" && format != "fm" && format != "row" {
		return nil, st, fmt.Errorf("unknown WM4 grouping %q", format)
	}
	bad := func() ([]byte, WM4Cost, error) { return nil, WM4Cost{}, fmt.Errorf("invalid flat WM4 file") }
	if len(src) < 8 || !bytes.Equal(src[:4], []byte{'W', 'M', '4', 1}) {
		return bad()
	}
	layout := models["hundred"]
	if le.Uint32(src[4:]) == uint32(models["merged"].f) {
		layout = models["merged"]
	}
	if le.Uint32(src[4:]) != uint32(layout.f) {
		return bad()
	}
	out := append(make([]byte, 0, len(src)), src[:8]...)
	src = src[8:]
	for _, f := range layout.fields() {
		n := f.size()
		if !f.quant {
			if len(src) < 4*n {
				return bad()
			}
			out = append(out, src[:4*n]...)
			src = src[4*n:]
			continue
		}
		rows, cols := f.shape[0], f.shape[1]
		off := 4 * rows
		if len(src) < off+4+n/32 {
			return bad()
		}
		word := le.Uint32(src[off:])
		masked := word>>31 == 1
		stored := int(word & 0x7fffffff)
		if stored > n || (!masked && stored != n) {
			return bad()
		}
		start := off + 4 + n/32
		steps := src[off+4 : start]
		for _, s := range steps {
			if s < 1 || s > 18 {
				return bad()
			}
		}
		var mask []byte
		if masked {
			if len(src) < start+n/8 {
				return bad()
			}
			mask = src[start : start+n/8]
			start += n / 8
		}
		end := (start + (stored+1)/2 + 3) &^ 3
		if end > len(src) {
			return bad()
		}
		st.DenseTerms += n
		st.OriginalTerms += stored
		st.Groups += n / 32
		if f.name == "embed.weight" {
			if masked {
				return bad()
			}
			st.Terms += n
			st.Modes[0] += n / 32
			out = append(out, src[:end]...)
			src = src[end:]
			continue
		}
		q := make([]byte, n)
		k := 0
		for i := range q {
			if masked && mask[i/8]&(1<<uint(i%8)) == 0 {
				continue
			}
			if k >= stored {
				return bad()
			}
			q[i] = (src[start+k/2] >> uint(4*(k%2))) & 15
			if q[i] == 8 || (masked && q[i] == 0) {
				return bad()
			}
			k++
		}
		if k != stored {
			return bad()
		}
		parents := parentRows(f, format != "block")
		out = append(out, src[:off]...)
		header := len(out)
		out = le.AppendUint32(out, 0)
		out = le.AppendUint32(out, uint32(parents))
		tag := uint32(1 << 30)
		for p := range parents {
			if format == "row" {
				tag = 3 << 30
				out = appendRowPatch(out, q, steps, p, parents, cols, &st)
				continue
			}
			for r := p; r < rows; r += parents {
				for c := 0; c < cols; c += 32 {
					i := r*cols + c
					var base []byte
					if r != p {
						j := p*cols + c
						base = q[j : j+32]
					}
					b := selectBlock(q[i:i+32], base)
					out = b.append(out, steps[i/32], &st)
				}
			}
		}
		le.PutUint32(out[header:], tag|uint32(len(out)-header-8))
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		src = src[end:]
	}
	if len(src) != 0 {
		return bad()
	}
	return out, st, nil
}

// A dense representative, followed by a list of changed groups per child.
// The largest row has 136 groups, so counts and indices each fit one byte.
func appendRowPatch(dst, q, steps []byte, p, parents, cols int, st *WM4Cost) []byte {
	base := p * cols
	dst = append(dst, steps[base/32:(base+cols)/32]...)
	for i := base; i < base+cols; i += 2 {
		dst = append(dst, q[i]|q[i+1]<<4)
	}
	st.Modes[0] += cols / 32
	st.Terms += cols
	for row := base + parents*cols; row < len(q); row += parents * cols {
		count := len(dst)
		dst = append(dst, 0)
		for c := 0; c < cols; c += 32 {
			i, j := row+c, base+c
			step := steps[i/32]
			if step == steps[j/32] && bytes.Equal(q[i:i+32], q[j:j+32]) {
				st.Modes[2]++
				continue
			}
			dst[count]++
			dst = append(dst, byte(c/32))
			b := selectBlock(q[i:i+32], q[j:j+32])
			dst = b.append(dst, step, st)
		}
	}
	return dst
}

// WM4MaskOverlay shares all non-FFN tensors with Q4 in the four-way
// benchmark image. Validate the actual common prefix and suffix first.
func WM4MaskOverlay(dense, sparse []byte) ([]byte, error) {
	prefix, denseFFN, maskedFFN := 8, 0, 0
	for _, f := range models["hundred"].fields() {
		if f.name == "final.weight" {
			break
		}
		n := 4 * f.size()
		if f.quant {
			n = 4*f.shape[0] + 4 + f.size()/32 + f.size()/2
		}
		if f.name == "layers.0.gate.weight" || denseFFN != 0 {
			denseFFN += n
			maskedFFN += n - f.size()/8 // one position bit plus two bits of values per weight
		} else {
			prefix += n
		}
	}
	if len(dense) < prefix+denseFFN || len(sparse) < prefix+maskedFFN ||
		!bytes.Equal(dense[:prefix], sparse[:prefix]) ||
		!bytes.Equal(dense[prefix+denseFFN:], sparse[prefix+maskedFFN:]) {
		return nil, fmt.Errorf("WM4 overlay: non-FFN tensors must be byte identical")
	}
	return sparse[prefix : prefix+maskedFFN], nil
}
