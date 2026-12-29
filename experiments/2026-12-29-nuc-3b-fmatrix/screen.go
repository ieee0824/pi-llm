//go:build nuc_fmatrix

// Lossless integer screen. Stream the pinned QW41 without changing it.
// No inference, model writes, or data-dependent choice of test activations.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"runtime"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const digest = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7"
const group = 32

func check(ok bool) {
	if !ok {
		panic("unexpected model layout or non-exact integer result")
	}
}

type histogram [129]int64

func (h *histogram) print(key, name string) {
	var n, exceptions, fit int64
	for i, count := range h {
		n += count
		exceptions += int64(i) * count
		if i <= 16 {
			fit += count
		}
	}
	percentile := func(p int64) int {
		var total int64
		for i, count := range h {
			total += count
			if total*100 >= p*n {
				return i
			}
		}
		panic("percentile")
	}
	check(n > 0)
	fmt.Printf("%s,%s,%d,%d,%.8f,%d,%d,%d,%.8f,%d,%d\n", key, name, n, exceptions,
		100.0*float64(exceptions)/float64(n*128), percentile(50), percentile(95), fit,
		100.0*float64(fit)/float64(n), 20*fit, 20*fit-n)
}

type measure [3]histogram

func (m *measure) print(key string) {
	for i, name := range []string{"2bit", "3bit", "best8"} {
		m[i].print(key, name)
	}
}

type codes [group]byte
type activation struct {
	x   [group]int32
	sum int32
	t   [2][16]int32
}

func inputs(pattern int) (a activation) {
	for i := range a.x {
		switch pattern % 4 {
		case 0:
			a.x[i] = -32768
		case 1:
			a.x[i] = 32767
		case 2:
			a.x[i] = -32768 + 65535*int32(i%2)
		case 3:
			a.x[i] = int32(int16(1931 + 15577*i))
		}
		a.sum += a.x[i]
	}
	for j := range a.t[0] {
		a.t[0][j] = int32(j)*a.x[0] - 8*a.sum
		a.t[1][j] = int32(j) * a.x[1]
	}
	return
}

// 16 rows x 8 columns occupy 64 bytes. Restore logical column order
// before assigning exception positions or forming the leading pair.
func unpack(raw []byte, lane int) (out codes) {
	for j := 0; j < group; j += 8 {
		at := lane*4 + j*8
		for k := 0; k < 4; k++ {
			b := raw[at+k]
			out[j+k], out[j+4+k] = b&15, b>>4
		}
	}
	return
}

func (c *codes) counts() (two, three, free int) {
	var freq [16]int
	for _, v := range c {
		freq[v]++
		if v < 6 || v >= 10 {
			two++
		}
		if v < 4 || v >= 12 {
			three++
		}
	}
	// The eight least frequent codes require exceptions even if the
	// per-group choice of the other eight codes were free to transmit.
	for i := 1; i < len(freq); i++ {
		v, j := freq[i], i
		for j > 0 && freq[j-1] > v {
			freq[j] = freq[j-1]
			j--
		}
		freq[j] = v
	}
	for _, v := range freq[:8] {
		free += v
	}
	return
}

func (c *codes) reference(a *activation) int64 {
	var s int64
	for j, v := range c {
		s += (int64(v) - 8) * int64(a.x[j])
	}
	return s
}

func (c *codes) leading(a *activation) int32 {
	l, r := a.t[0][c[0]], a.t[1][c[1]]
	for i := 2; i < group; i += 2 {
		l += int32(c[i]) * a.x[i]
		r += int32(c[i+1]) * a.x[i+1]
	}
	return l + r
}

func paired(h, l *codes, a *activation) {
	s, t := -136*a.sum, -8*a.sum
	for i, x := range a.x {
		u := h[i]<<4 | l[i]
		s += int32(u) * x
		t += int32(u&15) * x
	}
	x, y := h.reference(a), l.reference(a)
	check((s-t)&15 == 0 && int64((s-t)>>4) == x && int64(t) == y)
	check(int64(h.leading(a)) == x && int64(l.leading(a)) == y)
}

func edges() {
	for u := 0; u < 256; u++ {
		h, l := u>>4, u&15
		for x := -32768; x <= 32767; x++ {
			v := int32(x)
			s, t := int32(u)*v-136*v, int32(l)*v-8*v
			check((s-t)&15 == 0 && int64((s-t)>>4) == int64(h-8)*int64(x) && int64(t) == int64(l-8)*int64(x))
			check(int32(h)*v-8*v == int32(h-8)*v)
		}
		for k := 0; k < 4; k++ {
			a := inputs(k)
			var high, low codes
			for j := range high {
				high[j], low[j] = byte(h), byte(l)
			}
			paired(&high, &low, &a)
		}
	}
}

func main() {
	runtime.GOMAXPROCS(1)
	if len(os.Args) != 2 {
		panic("expected path to QW41 3B C")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	hash := sha256.New()
	length, err := io.Copy(hash, f)
	check(err == nil && length == int64(q.Coder3.Size()) && fmt.Sprintf("%x", hash.Sum(nil)) == digest)
	edges()
	fmt.Fprintln(os.Stderr, "sha256", digest, "bytes", length, "i16 cases", 256*65536, "extreme groups", 256*4)
	fmt.Println("key,form,windows,exceptions,pct_exceptions,p50,p95,fit16,pct_fit16,max_saved_bits,after_flag_bits")
	patterns := [4]activation{inputs(0), inputs(1), inputs(2), inputs(3)}
	var total measure
	var elements int64
	matrices := 0
	buf := make([]byte, 16*11008/2)
	for _, m := range q.Coder3.Layout() {
		if m.Cols == 0 {
			continue
		}
		check(m.Rows%16 == 0 && m.Cols%128 == 0 && q.G == group)
		strip := buf[:16*m.Cols/2]
		var stats measure
		for row := 0; row < m.Rows; row += 16 {
			_, err = f.ReadAt(strip, int64(m.Off+row*m.Cols/2))
			check(err == nil)
			for lane := 0; lane < 8; lane++ {
				for col := 0; col < m.Cols; col += 128 {
					var count [2][3]int
					for j := 0; j < 4; j++ {
						g := col/32 + j
						raw := strip[256*g : 256*(g+1)]
						high, low := unpack(raw, lane), unpack(raw, lane+8)
						paired(&high, &low, &patterns[(lane+g+row/16)%4])
						for k, c := range [2]*codes{&high, &low} {
							x, y, z := c.counts()
							count[k][0] += x
							count[k][1] += y
							count[k][2] += z
						}
					}
					for _, r := range count {
						for k, v := range r {
							stats[k][v]++
						}
					}
				}
			}
		}
		stats.print(m.Key)
		for k, h := range stats {
			var n int64
			for j, v := range h {
				total[k][j] += v
				n += v
			}
			check(n*128 == int64(m.Rows*m.Cols))
		}
		matrices++
		elements += int64(m.Rows * m.Cols)
	}
	check(matrices == 253 && elements == int64(q.Coder3.Weights()))
	total.print("ALL")
	fmt.Fprintln(os.Stderr, "matrices", matrices, "weights", elements, "checked groups", elements/32)
}
