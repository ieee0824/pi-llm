//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	dense = iota
	row
	peak
	mask
	patch
	ans
	rowANS
)

var codecs = []string{"q4pair32", "q4row", "peak", "mask", "patch", "ans", "row-ans"}

const magic = "SFM1"

func prefix(header []byte, id int) []byte {
	b := append([]byte(magic), byte(id))
	b = le.AppendUint32(b, uint32(len(header)))
	return append(b, header...)
}
func pathFor(dir string, id int) string    { return filepath.Join(dir, codecs[id]+".sfm") }
func frame(b []byte) []byte                { return le.AppendUint32(nil, uint32(len(b))) }
func storeFrame(f io.Writer, b []byte) int { put(f, frame(b)); put(f, b); return 4 + len(b) }

func pack(dir string) {
	start := time.Now()
	s := openModel(dir)
	defer s.file.Close()
	var files []*os.File
	for i := range codecs {
		f, err := os.Create(pathFor(dir, i) + ".part")
		check(err)
		put(f, prefix(s.header, i))
		files = append(files, f)
	}
	st := []stats{}
	norms := 0
	for _, t := range s.tensors {
		raw := s.load(t)
		if len(t.Shape) == 1 {
			norms += len(raw) / 2
			for _, f := range files {
				storeFrame(f, raw)
			}
			continue
		}
		full := blank(t.Shape[0], t.Shape[1], 32)
		r := stats{Name: t.Name}
		for a := range t.tiles {
			w := a.weights(raw, full.k)
			native, q, e := project(w, a.m, a.k, true)
			full.insert(a, q)
			r.QErrorSq += e.SSE
			r.QZero += e.Zero
			r.DenseBytes += storeFrame(files[dense], native)
			r.PeakBytes += storeFrame(files[peak], peakDense(q))
			r.MaskBytes += storeFrame(files[mask], encodeBlocks(q, false, &stats{}))
			r.PatchBytes += storeFrame(files[patch], encodeBlocks(q, true, &r))
			r.ANSBytes += storeFrame(files[ans], entropy(q))
			native, q, e = project(w, a.m, a.k, false)
			r.RowErrorSq += e.SSE
			r.RowZero += e.Zero
			r.RowBytes += storeFrame(files[row], native)
			r.RowANSBytes += storeFrame(files[rowANS], entropy(q))
		}
		inspect(raw, full, &r)
		st = append(st, r)
		if len(st) <= 3 || len(st)%10 == 0 {
			fmt.Printf("%s %s matrix=%d zeros=%d/%d dup=%d patches=%d ans=%d elapsed=%.1fs\n", dir, t.Name, len(st), r.QZero, r.Elements, r.QDupGroups, r.ParentGroups, r.ANSBytes, time.Since(start).Seconds())
		}
	}
	for id, f := range files {
		check(f.Close())
		check(os.Rename(f.Name(), pathFor(dir, id)))
	}
	data, err := json.MarshalIndent(st, "", "  ")
	check(err)
	check(os.WriteFile(filepath.Join(dir, "matrices.json"), append(data, '\n'), 0644))
	fmt.Printf("%s pack done matrices=%d norms=%d elapsed=%.1fs\n", dir, len(st), norms, time.Since(start).Seconds())
}

func unpackTile(id int, b []byte, a tile) []byte {
	switch id {
	case dense, row:
		return b
	case peak:
		return unpeak(b, a.m, a.k).native()
	case mask, patch:
		return decodeBlocks(b, a.m, a.k).native()
	case ans:
		return unentropy(b, a.m, a.k, 32).native()
	case rowANS:
		return unentropy(b, a.m, a.k, a.k).native()
	}
	panic("unknown format")
}

// This separate pass reads the persisted files and compares every frame,
// not just projections on a sample. All container bytes are hashed.
func verify(dir string) {
	start := time.Now()
	s := openModel(dir)
	defer s.file.Close()
	var readers []io.Reader
	var files []*os.File
	var hashes []hash.Hash
	var sizes []int64
	for i := range codecs {
		f, e := os.Open(pathFor(dir, i))
		check(e)
		st, e := f.Stat()
		check(e)
		sizes = append(sizes, st.Size())
		h := sha256.New()
		hashes = append(hashes, h)
		r := io.TeeReader(f, h)
		readers = append(readers, r)
		files = append(files, f)
		pre := prefix(s.header, i)
		require(bytes.Equal(pre, read(r, len(pre))), "header %s", codecs[i])
	}
	frames, elements := 0, 0
	for _, t := range s.tensors {
		raw := s.load(t)
		for a := range t.tiles {
			ref, alt := raw, raw
			if len(t.Shape) == 2 {
				w := a.weights(raw, t.Shape[1])
				ref, _, _ = project(w, a.m, a.k, true)
				alt, _, _ = project(w, a.m, a.k, false)
			}
			frames++
			elements += a.m * a.k
			for i, r := range readers {
				n := int(le.Uint32(read(r, 4)))
				require(n > 0 && n <= a.m*a.k*3+4096, "unsafe frame size")
				b := read(r, n)
				if len(t.Shape) == 2 {
					b = unpackTile(i, b, a)
				}
				want := ref
				if i == row || i == rowANS {
					want = alt
				}
				require(bytes.Equal(b, want), "mismatch %s %s tile %v", codecs[i], t.Name, a)
			}
		}
	}
	var out bytes.Buffer
	fmt.Fprintln(&out, "codec,reference,bytes,frames,elements_verified,file_sha256")
	for i, f := range files {
		var tmp [1]byte
		n, err := f.Read(tmp[:])
		require(n == 0 && err == io.EOF, "trailing data %s", codecs[i])
		check(f.Close())
		base := dense
		if i == row || i == rowANS {
			base = row
		}
		fmt.Fprintf(&out, "%s,%s,%d,%d,%d,%x\n", codecs[i], codecs[base], sizes[i], frames, elements, hashes[i].Sum(nil))
	}
	check(os.WriteFile(filepath.Join(dir, "verify.csv"), out.Bytes(), 0644))
	fmt.Printf("%s verify done elapsed=%.1fs\n%s", dir, time.Since(start).Seconds(), out.String())
}
