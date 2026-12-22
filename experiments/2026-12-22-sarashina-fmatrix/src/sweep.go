//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
)

var widths = []int{128, 256, 512}

func segment(w []float32, m, k, g int) (logical, errorStats) {
	q := blank(m, k, g)
	num := (k + g - 1) / g
	var st errorStats
	for start := 0; start < m*num; start += 8192 {
		n := min(8192, m*num-start)
		padded := make([]float32, n*g)
		for j := 0; j < n; j++ {
			r, c := (start+j)/num, (start+j)%num*g
			copy(padded[j*g:(j+1)*g], w[r*k+c:r*k+min(k, c+g)])
		}
		_, local, e := project(padded, n, g, false)
		st.SSE += e.SSE
		st.Zero += e.Zero
		copy(q.peaks[start:], local.peaks)
		for j := 0; j < n; j++ {
			r, c := (start+j)/num, (start+j)%num*g
			copy(q.codes[r*k+c:r*k+min(k, c+g)], local.codes[j*g:(j+1)*g])
			if c+g > k {
				st.Zero -= c + g - k
			}
		}
	}
	return q, st
}

func feed(h hash.Hash, q logical) {
	put(h, q.codes)
	b := make([]byte, len(q.peaks)*4)
	for j, p := range q.peaks {
		le.PutUint32(b[4*j:], math.Float32bits(scale(p)))
	}
	put(h, b)
}

func sweepPath(dir string, g int) string { return filepath.Join(dir, fmt.Sprintf("g%d.sfm", g)) }
func sweep(dir string) {
	sweepGroups(dir, widths, 0, "sweep.csv")
}
func sweepGroups(dir string, groups []int, offset int, report string) {
	start := time.Now()
	s := openModel(dir)
	defer s.file.Close()
	var table bytes.Buffer
	fmt.Fprintln(&table, "group,bytes,relative_error,zero_fraction,elements_verified,coefficient_sha256,file_sha256")
	for index, g := range groups {
		path := sweepPath(dir, g)
		f, err := os.Create(path + ".part")
		check(err)
		header := prefix(s.header, len(codecs)+offset+index)
		put(f, header)
		digest := sha256.New()
		var errSq, norm float64
		elements, count, zeros := 0, 0, 0
		for _, t := range s.tensors {
			raw := s.load(t)
			elements += len(raw) / 2
			if len(t.Shape) == 1 {
				storeFrame(f, raw)
				put(digest, raw)
				continue
			}
			for a := range t.tiles {
				w := a.weights(raw, t.Shape[1])
				for _, v := range w {
					norm += float64(v) * float64(v)
				}
				q, e := segment(w, a.m, a.k, g)
				count += len(w)
				zeros += e.Zero
				errSq += e.SSE
				feed(digest, q)
				storeFrame(f, entropy(q))
			}
		}
		check(f.Close())
		f, err = os.Open(path + ".part")
		check(err)
		info, err := f.Stat()
		check(err)
		sum, h := sha256.New(), sha256.New()
		r := io.TeeReader(f, sum)
		require(bytes.Equal(read(r, len(header)), header), "sweep header")
		for _, t := range s.tensors {
			for a := range t.tiles {
				n := int(le.Uint32(read(r, 4)))
				require(n > 0 && n < 3*a.m*a.k+4096, "frame")
				b := read(r, n)
				if len(t.Shape) == 1 {
					put(h, b)
				} else {
					feed(h, unentropy(b, a.m, a.k, g))
				}
			}
		}
		pos, err := f.Seek(0, io.SeekCurrent)
		check(err)
		require(pos == info.Size() && bytes.Equal(digest.Sum(nil), h.Sum(nil)), "sweep file verification")
		check(f.Close())
		check(os.Rename(path+".part", path))
		fmt.Fprintf(&table, "%d,%d,%.9f,%.9f,%d,%x,%x\n", g, info.Size(), math.Sqrt(errSq/norm), float64(zeros)/float64(count), elements, h.Sum(nil), sum.Sum(nil))
		fmt.Printf("%s g%d bytes=%d err=%.4f elapsed=%.1fs\n", dir, g, info.Size(), math.Sqrt(errSq/norm), time.Since(start).Seconds())
	}
	check(os.WriteFile(filepath.Join(dir, report), table.Bytes(), 0644))
}
