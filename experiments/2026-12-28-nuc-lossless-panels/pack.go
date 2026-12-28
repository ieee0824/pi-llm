//go:build nuc_lossless

// Exhaustive lossless size screen. No replacement or write access to the model.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sort"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const digest = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7"
const (
	A = iota // 4-bit IDs per value
	B        // 6-bit IDs per pair
)

var le = binary.LittleEndian

func round(x int) int { return (x + 63) &^ 63 }
func check(ok bool) {
	if !ok {
		panic("lossless format check failed")
	}
}

// Each 16-row strip has its own table. Keep untouched code bytes after
// the scales so the last 64-byte scale read also stays inside this strip.
type encoder struct {
	seen  [65536]uint32
	ids   [65536]byte
	epoch uint32
}

func (e *encoder) pack(kind int, buf, codes, scales []byte) ([]byte, bool) {
	g := len(scales) / 64
	check(g > 0 && g%8 == 0 && len(scales) == g*64 && len(codes) == g*256 && (kind == A || kind == B))
	e.epoch++
	if e.epoch == 0 {
		clear(e.seen[:])
		e.epoch = 1
	}
	header, limit := 64, 16
	if kind == B {
		header, limit = 128, 64
	}
	row := buf[:g*320]
	if header >= 8*g {
		copy(row, scales)
		copy(row[len(scales):], codes)
		return row, false
	}
	clear(row[:header])
	n, at := 0, header
	for i := 0; i < len(scales); i += 8 {
		s := scales[i : i+8]
		var id [2]byte
		for j := 0; j < 2; j++ {
			k := uint16(s[4*j+3])
			if kind == B {
				k |= uint16(s[7]) << 8
			}
			if e.seen[k] != e.epoch {
				if n == limit {
					copy(row, scales)
					copy(row[len(scales):], codes)
					return row, false
				}
				e.seen[k], e.ids[k] = e.epoch, byte(n)
				row[n] = byte(k)
				if kind == B {
					row[n+64] = byte(k >> 8)
				}
				n++
			}
			id[j] = e.ids[k]
			if kind == B {
				break
			}
		}
		p := row[at : at+7]
		copy(p[:3], s[:3])
		if kind == A {
			high := le.Uint32(s[4:])&0xFFFFFF | uint32(id[1])<<24
			le.PutUint32(p[3:], high<<4|uint32(id[0]))
		} else {
			p[3] = id[0]
			copy(p[4:], s[4:7])
		}
		at += 7
	}
	if kind == A {
		for i := 16; i < 64; i += 16 {
			copy(row[i:], row[:16])
		}
	}
	copy(row[at:], codes)
	return row[:at+len(codes)], true
}

// Model the two VPERMB gather patterns, masked VPSRLD and masked table
// lookups independently of the encoder. No floating point operation.
var selectors = [2][8]byte{{0, 1, 2, 3, 3, 4, 5, 6}, {0, 1, 2, 3, 4, 5, 6, 3}}

func decode(kind int, packed bool, row, out []byte) ([]byte, bool) {
	n := len(out) / 64
	if n == 0 || n%8 != 0 || len(out) != n*64 || (kind != A && kind != B) {
		return nil, false
	}
	if !packed {
		if len(row) != 320*n {
			return nil, false
		}
		copy(out, row)
		return row[len(out):], true
	}
	header := 64 * (kind + 1)
	if len(row) != header+312*n {
		return nil, false
	}
	src := row[header:]
	for i := 0; i < n; i++ {
		input := src[i*56 : i*56+64]
		dest := out[i*64 : i*64+64]
		for pair := 0; pair < 8; pair++ {
			d := dest[8*pair : 8*pair+8]
			for j, sel := range selectors[kind] {
				d[j] = input[7*pair+int(sel)]
			}
			if kind == A {
				le.PutUint32(d[4:], le.Uint32(d[4:])>>4)
			}
			d[3] = row[d[3]&63]
			d[7] = row[kind*64+int(d[7]&63)]
		}
	}
	return src[n*56:], true
}

func coverage() int {
	type span struct{ off, size int }
	spans := []span{{0, q.Header}}
	fixed := q.Header
	for _, m := range q.Coder3.Layout() {
		if m.Cols == 0 {
			spans = append(spans, span{m.Off, 4 * m.Rows})
			fixed += 4 * m.Rows
		} else {
			check(m.Rows%16 == 0 && m.Cols%(q.G*8) == 0)
			spans = append(spans, span{m.Off, m.Rows * m.Cols / 2}, span{m.Scales, m.Rows * m.Cols / q.G * 4})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].off < spans[j].off })
	end := 0
	for _, r := range spans {
		check(end == r.off && r.size > 0)
		end += r.size
	}
	check(end == q.Coder3.Size())
	return fixed
}

type measurement struct {
	strips, scales, lowZero, raw, dictionary int
	fit                                      [2]int
	size                                     [2]int
	index                                    int
}

func (m measurement) print(key string, distinct string) {
	fmt.Printf("%s,%d,%d,%d,%s,%d,%d,%d,%d,%d,%d,%d\n", key, m.strips, m.scales, m.lowZero, distinct, m.raw, m.dictionary, m.index, m.fit[A], m.size[A], m.fit[B], m.size[B])
}
func main() {
	if len(os.Args) != 2 {
		panic("usage: pack <pinned 3B QW41>")
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	hash := sha256.New()
	length, err := io.Copy(hash, f)
	check(err == nil && length == int64(q.Coder3.Size()) && fmt.Sprintf("%x", hash.Sum(nil)) == digest)
	fixed := coverage()
	fmt.Fprintln(os.Stderr, "sha256", digest, "fixed", fixed, "bytes", length)
	fmt.Println("key,strips,scales,low16_zero,distinct_capped_65537,raw_bytes,dict_bytes,index_bytes,fit_a,a_bytes,fit_b,b_bytes")
	var enc encoder
	var total measurement
	count := 0
	for _, m := range q.Coder3.Layout() {
		if m.Cols == 0 {
			continue
		}
		count++
		g, rows := m.Cols/q.G, m.Rows/16
		var t measurement
		t.strips = rows
		t.scales = rows * g * 16
		t.raw = rows * g * 320
		t.index = round(4 * (rows + 1))
		unique := make(map[uint32]struct{})
		raw, transposed, out := make([]byte, 64*g), make([]byte, 64*g), make([]byte, 64*g)
		codes, row := make([]byte, 256*g), make([]byte, 320*g)
		index := [2][]uint32{make([]uint32, rows+1), make([]uint32, rows+1)}
		for r := 0; r < rows; r++ {
			_, err = f.ReadAt(codes, int64(m.Off+r*len(codes)))
			check(err == nil)
			_, err = f.ReadAt(raw, int64(m.Scales+r*len(raw)))
			check(err == nil)
			for lane := 0; lane < 16; lane++ {
				for j := 0; j < g; j++ {
					x := le.Uint32(raw[4*(lane*g+j):])
					if len(unique) <= 65536 {
						unique[x] = struct{}{}
					}
					if uint16(x) == 0 {
						t.lowZero++
					}
					le.PutUint32(transposed[4*(j*16+lane):], x)
				}
			}
			for k := A; k <= B; k++ {
				data, ok := enc.pack(k, row, codes, transposed)
				start := index[k][r]
				check(start%64 == 0 && len(data)%64 == 0)
				if ok {
					index[k][r] |= 1
					t.fit[k]++
				}
				index[k][r+1] = start + uint32(len(data))
				size := index[k][r+1] - (index[k][r] &^ 1)
				back, valid := decode(k, index[k][r]&1 == 1, data[:size], out)
				check(valid && bytes.Equal(back, codes) && bytes.Equal(out, transposed))
			}
		}
		t.dictionary = t.raw
		if len(unique) <= 65536 {
			t.dictionary = min(t.raw, 64+round(4*len(unique))+round(t.scales*2)+m.Rows*m.Cols/2)
		}
		total.scales += t.scales
		total.lowZero += t.lowZero
		total.raw += t.raw
		total.dictionary += t.dictionary
		total.index += t.index
		total.strips += t.strips
		for k := A; k <= B; k++ {
			t.size[k] = int(index[k][rows]) + t.index
			check(t.size[k] == t.raw-t.fit[k]*(8*g-64*(k+1))+t.index)
			total.size[k] += t.size[k]
			total.fit[k] += t.fit[k]
		}
		t.print(m.Key, fmt.Sprint(len(unique)))
	}
	check(count == 253 && total.raw+fixed == int(length) && total.scales*q.G == q.Coder3.Weights())
	total.print("ALL", "")
}
