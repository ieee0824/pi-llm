//go:build ignore

package qpu

import (
	"encoding/binary"
	"math"
	"math/big"
	"math/rand/v2"
	"os"
	"testing"
)

// Finite FP32 only. The default interpreter models round-to-nearest.
// VC4CL reports round-to-zero on VC4. Test that model independently.
var rtz = os.Getenv("FFN_RTZ") == "yes"

func flush(v uint32) uint32 {
	if v&0x7f800000 == 0 {
		return 0
	}
	if v&0x7f800000 == 0x7f800000 {
		panic("non-finite operand")
	}
	return v
}
func narrow(x, rem float64) uint32 {
	b := math.Float32bits(float32(x))
	r := float64(math.Float32frombits(b))
	// x+rem is exact. At a tie the residual sign is required: otherwise
	// adding a tiny opposite-sign operand to 1 would round back to 1.
	if (r > 0 && (r > x || r == x && rem < 0)) || (r < 0 && (r < x || r == x && rem > 0)) {
		b--
	}
	return flush(b)
}
func add32(a, b uint32) uint32 {
	if !rtz {
		return math.Float32bits(math.Float32frombits(a) + math.Float32frombits(b))
	}
	u := float64(math.Float32frombits(flush(a)))
	v := float64(math.Float32frombits(flush(b)))
	if math.Abs(v) > math.Abs(u) {
		u, v = v, u
	}
	s := u + v
	e := v - (s - u)
	return narrow(s, e)
}
func mul32(a, b uint32) uint32 {
	if !rtz {
		return math.Float32bits(math.Float32frombits(a) * math.Float32frombits(b))
	}
	return narrow(float64(math.Float32frombits(flush(a)))*float64(math.Float32frombits(flush(b))), 0)
}
func TestRound(t *testing.T) {
	orig := rtz
	defer func() { rtz = orig }()
	rtz = true
	if add32(0x3f800000, 0x80800000) != 0x3f7fffff {
		t.Fatal("tiny negative term")
	}
	if add32(add32(0x3f800000, math.Float32bits(3*0x1p-25)), 0xbf800000) != 0 {
		t.Fatal("cancellation")
	}
	r := rand.New(rand.NewPCG(17, 31))
	for range 10000 {
		a, b := r.Uint32(), r.Uint32()
		if a&0x7f800000 == 0x7f800000 || b&0x7f800000 == 0x7f800000 {
			continue
		}
		x := big.NewFloat(float64(math.Float32frombits(flush(a))))
		y := big.NewFloat(float64(math.Float32frombits(flush(b))))
		z := new(big.Float).SetPrec(24).SetMode(big.ToZero)
		for i, got := range []uint32{add32(a, b), mul32(a, b)} {
			if i == 0 {
				z.Add(x, y)
			} else {
				z.Mul(x, y)
			}
			v, _ := z.Float64()
			if math.Abs(v) > math.MaxFloat32 || math.Abs(v) < 0x1p-126 {
				continue
			}
			if want := math.Float32bits(float32(v)); got != want {
				t.Fatalf("%d %08x %08x: %08x != %08x", i, a, b, got, want)
			}
		}
	}
}

func inputName() string {
	if c := os.Getenv("FFN_CONFIRM"); c != "" {
		if len(c) != 1 || c[0] < '1' || c[0] > '3' {
			panic("invalid confirmation index")
		}
		return "../confirm-" + c + ".bin"
	}
	return "../inputs.bin"
}

// ARM runs on the original firmware startup settings (FZ and DN enabled).
// The input file contains whole rows, so every group aligns across widths.
func TestOracle(t *testing.T) {
	if !rtz {
		t.Fatal("expected towards-zero")
	}
	data, e := os.ReadFile("../inputs.bin")
	if e != nil || len(data) != 1277952 {
		t.Fatal("input data", e)
	}
	var out []byte
	for len(data) > 0 {
		v := binary.LittleEndian.Uint32(data)
		for j := 1; j < 32; j++ {
			v = add32(v, binary.LittleEndian.Uint32(data[4*j:]))
		}
		out = binary.LittleEndian.AppendUint32(out, mul32(v, 0x41000000))
		data = data[128:]
	}
	if e := os.WriteFile("correction.bin", out, 0600); e != nil {
		t.Fatal(e)
	}
}
