//go:build sarafm

package main

// Independent static byte rANS streams per tile. This is a storage
// comparison, not an additional capability of the upstream library.
const probBits = 12
const prob = 1 << probBits
const lower = 1 << 23

type interval struct{ start, freq uint32 }

func compressBytes(out, src []byte) []byte {
	var cnt [256]int
	for _, b := range src {
		cnt[b]++
	}
	n := 0
	for _, v := range cnt {
		if v > 0 {
			n++
		}
	}
	begin := len(out)
	out = le.AppendUint16(out, uint16(n))
	var tab [256]interval
	var sum uint32
	acc := 0
	for i, v := range cnt {
		if v == 0 {
			continue
		}
		acc += v * (prob - n)
		f := uint32(1 + acc/len(src))
		acc %= len(src)
		tab[i] = interval{sum, f}
		sum += f
		out = append(out, byte(i))
		out = le.AppendUint16(out, uint16(f))
	}
	require(sum == prob, "frequency normalization")
	state := uint32(lower)
	first := len(out)
	for i := len(src) - 1; i >= 0; i-- {
		u := tab[src[i]]
		for state >= u.freq*((lower>>probBits)<<8) {
			out = append(out, byte(state))
			state >>= 8
		}
		state = (state/u.freq)<<probBits + state%u.freq + u.start
	}
	if len(out)+4 >= begin+2+len(src) {
		return append(le.AppendUint16(out[:begin], 0), src...)
	}
	out = append(out, byte(state>>24), byte(state>>16), byte(state>>8), byte(state))
	for i, j := first, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
func expandBytes(src, out []byte) []byte {
	n := int(le.Uint16(src))
	src = src[2:]
	if n == 0 {
		copy(out, src[:len(out)])
		return src[len(out):]
	}
	var lookup [prob]byte
	var tab [256]interval
	var sum uint32
	for range n {
		b, f := src[0], uint32(le.Uint16(src[1:]))
		src = src[3:]
		require(f > 0 && sum+f <= prob && tab[b].freq == 0, "bad frequency")
		tab[b] = interval{sum, f}
		for j := sum; j < sum+f; j++ {
			lookup[j] = b
		}
		sum += f
	}
	require(sum == prob, "bad total")
	x := le.Uint32(src)
	src = src[4:]
	for i := range out {
		slot := x & (prob - 1)
		b := lookup[slot]
		out[i] = b
		u := tab[b]
		x = u.freq*(x>>probBits) + slot - u.start
		for x < lower {
			x = x<<8 | uint32(src[0])
			src = src[1:]
		}
	}
	require(x == lower, "bad final state")
	return src
}
func entropy(q logical) []byte {
	out := compressBytes(make([]byte, 0, len(q.codes)/2+2*len(q.peaks)+1024), q.codes)
	b := make([]byte, len(q.peaks))
	for _, shift := range []int{0, 8} {
		for i, p := range q.peaks {
			b[i] = byte(p >> shift)
		}
		out = compressBytes(out, b)
	}
	return out
}
func unentropy(b []byte, m, k, g int) logical {
	q := blank(m, k, g)
	b = expandBytes(b, q.codes)
	tmp := make([]byte, len(q.peaks))
	for _, shift := range []int{0, 8} {
		b = expandBytes(b, tmp)
		for i, t := range tmp {
			q.peaks[i] |= uint16(t) << shift
		}
	}
	require(len(b) == 0, "trailing entropy stream")
	return q
}
func peakDense(q logical) []byte {
	out := make([]byte, len(q.codes)/2, len(q.codes)/2+len(q.peaks)*2)
	for i := range out {
		out[i] = q.codes[2*i] | q.codes[2*i+1]<<4
	}
	for _, p := range q.peaks {
		out = le.AppendUint16(out, p)
	}
	return out
}
func unpeak(b []byte, m, k int) logical {
	require(len(b) == m*k/32*18, "peak length")
	q := blank(m, k, 32)
	for i := range q.codes {
		q.codes[i] = nibble(b, i)
	}
	for i := range q.peaks {
		q.peaks[i] = le.Uint16(b[m*k/2+i*2:])
	}
	return q
}
