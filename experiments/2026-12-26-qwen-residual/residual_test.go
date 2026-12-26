//go:build qwf

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"math/bits"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func TestDamagedEnvelope(t *testing.T) {
	file := filepath.Join(t.TempDir(), "test.qrs")
	write := func(p []byte) {
		t.Helper()
		if err := os.WriteFile(file, p, 0600); err != nil {
			t.Fatal(err)
		}
	}
	seal := func(body []byte) []byte {
		d := sha256.Sum256(body)
		return append(slices.Clone(body), d[:]...)
	}
	sum, err := hex.DecodeString(baseSHA)
	if err != nil {
		t.Fatal(err)
	}
	body := q.LE.AppendUint16([]byte{'Q', 'R', 'S', '1', 1, 0}, rowsPerBlock)
	body = append(body, sum...)
	body = append(body, q.ArchiveHeader()...)
	body = append(body, 42)
	p := seal(body)
	write(p)
	if !slices.Equal(openData(file, false).data, []byte{42}) {
		t.Fatal("valid envelope")
	}
	reject := func(b []byte) {
		t.Helper()
		write(b)
		defer func() {
			if recover() == nil {
				t.Error("accepted damaged envelope")
			}
		}()
		openData(file, false)
	}
	reject(p[:7])
	reject(p[:len(p)-1])
	p[len(body)-1] ^= 1
	reject(p)
	// Recompute the checksum so that the header checks are also exercised.
	for _, i := range []int{0, 4, 5, 6, 8, 40} {
		b := slices.Clone(body)
		b[i] ^= 1
		reject(seal(b))
	}
}

func TestSurveyModes(t *testing.T) {
	// Independent check of the upper-bit and centered masks, including
	// the signed limits. Use a different distribution in every group.
	rng := rand.New(rand.NewPCG(501, 894))
	for range 128 {
		x := make([]int8, 128)
		for i := range x {
			x[i] = int8(rng.IntN(16) - 8)
		}
		var v methodStats
		v.add(x, frequent(x).top())
		for j, b := range []int{2, 3} {
			var upper, center int
			for _, q := range x {
				hi := (q >> (4 - b)) << (4 - b)
				if q != hi {
					upper++
				}
				bound := int8(1 << (b - 1))
				_, d := splitMod(q, b)
				outside := q < -bound || q >= bound
				if (d != 0) != outside {
					t.Fatal("modular residual mask", b, q)
				}
				if outside {
					center++
				}
			}
			if v[j][0].Tiles[upper] != 1 || v[j][1].Tiles[center] != 1 {
				t.Fatal("inconsistent masks", b, upper, center)
			}
		}
	}
}

func TestFixedSplit(t *testing.T) {
	for _, b := range []int{2, 3} {
		for x := int8(-8); x < 8; x++ {
			lo, d := splitMod(x, b)
			if combineMod(lo, d, b) != x || lo >= 1<<b || d >= 16>>b {
				t.Fatal(x, b, lo, d)
			}
		}
		for _, n := range []int{1, 17, 32, 67, 128} {
			a := make([]int8, n*128)
			for i := range n {
				for j := range i % 24 {
					a[i*128+j] = int8(-8 + j%3)
				}
			}
			for _, match := range []bool{false, true} {
				p, c := fixedPack(a, b, match)
				if len(p) != c.bytes() || !slices.Equal(a, fixedUnpack(p, len(a), b, match)) {
					t.Fatal(n, b, match)
				}
			}
		}
		a := make([]int8, 128)
		for _, j := range []int{1, 2, 9, 10, 37, 38, 45, 46, 54, 74, 82, 83, 90, 110, 118, 119} {
			a[j] = -8
		}
		p, c := fixedPack(a, b, true)
		if c.Spills != 5 || !slices.Equal(a, fixedUnpack(p, len(a), b, true)) {
			t.Fatal("5 deliberate spills", b, c)
		}
	}
}
func TestSurvey(t *testing.T) {
	rng := rand.New(rand.NewPCG(2026, 1226))
	for range 1000 {
		var h hist16
		for range 32 {
			h[rng.IntN(16)]++
		}
		v := h
		slices.Sort(v[:])
		for i, m := range h.top() {
			want := 0
			for _, n := range v[:16-(4<<i)] {
				want += n
			}
			if bits.OnesCount16(m) != 4<<i || missing(h, m) != want {
				t.Fatal(h, m, want)
			}
		}
	}
}

// All signed codes, short frequency streams, an entirely referenced page,
// empty clips, all peaks and uneven final bytes for the combinatorial ranks.
func TestSplitANS(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 123))
	for _, k := range []int{128, 896, 4864} {
		pg := page{m: 16, k: k, sc: make([]byte, 16*k/8)}
		for i := range pg.sc {
			pg.sc[i] = byte(rng.Uint32())
		}
		for trial := range 6 {
			a := make([]int8, 16*k)
			pg.refs = make([]uint32, len(a)/32)
			for g := range pg.refs {
				if trial == 4 || trial == 5 && g%3 == 0 {
					pg.refs[g] = 1
					continue
				}
				for j := range 32 {
					x := int8(rng.IntN(16) - 8)
					switch trial {
					case 0:
						x = -8
					case 1:
						x = 0
					case 2:
						x = 7
					case 3:
						x = int8(j%16 - 8)
					}
					a[32*g+j] = x
				}
			}
			for name, enc := range encoders {
				if name == "match" || name == "flat" {
					continue
				}
				for _, b := range []int{2, 3} {
					p, c := enc(pg, a, b)
					if len(p) != c.bytes() || !slices.Equal(a, decoders[name](pg, p, b)) {
						t.Fatal(k, trial, name, b, len(p), c)
					}
				}
			}
			raw, size := packEnds(pg, a, 4, 0)
			if len(raw) != size.bytes() || !slices.Equal(a, unpackEnds(pg, raw, 4)) {
				t.Fatal("unsplit control", k, trial)
			}
		}
	}
}
