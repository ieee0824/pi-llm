//go:build sarafm

package main

import (
	"encoding/csv"
	"math"
	"slices"
	"testing"
)

func TestKVPlan(t *testing.T) {
	rank := make([]int, kvLayers)
	for i := range rank {
		rank[i] = i
	}
	sizes := map[string]float64{"bf16": 120, "k8v8": 63, "k7v8": 59.25, "k8v7": 59.25, "k8v4": 48, "even8": 58, "sel8": 58, "sel5": 59.875}
	for _, p := range kvPlans(rank) {
		if float64(p.bytes())/(1<<20) != sizes[p.Name] {
			t.Fatal(p.Name, p.bytes())
		}
		b := kvRequest(p, []int{8, 202, 1})
		if string(b[:4]) != "KV01" || len(b) != 64+3*4 || le.Uint32(b[4:]) != 2 || int(le.Uint32(b[8:])) != p.bytes() ||
			!slices.Equal(b[16:40], p.K[:]) || !slices.Equal(b[40:64], p.V[:]) || le.Uint32(b[68:]) != 202 {
			t.Fatal("bad request", p.Name)
		}
	}
}
func TestKVQuant(t *testing.T) {
	for _, bits := range []byte{4, 7, 8, 16} {
		x := make([]float32, kvDim*3)
		for i := 0; i < 2*kvDim; i++ {
			x[i] = float32(math.Sin(float64(100 * i)))
		}
		x[0] = 1
		x[1] = -1
		x[kvDim] = 25
		want := slices.Clone(x)
		kvRound(x, bits)
		for j, y := range want {
			val := bf(asBF16(y))
			if bits != 16 {
				peak := []float32{1, 25, 1}[j/kvDim]
				sc := peak / float32((int32(1)<<(bits-1))-1)
				val = float32(math.Round(float64(val/sc))) * sc
			}
			if x[j] != val {
				t.Fatalf("bits %d item %d: got %v want %v", bits, j, x[j], val)
			}
		}
	}
}
func TestKVCausal(t *testing.T) {
	a := architecture{D: 1280, H: 16, Head: 80, KV: 8, Layers: 1, Theta: 500000}
	sample := func(n, s int) []float32 {
		x := make([]float32, n)
		for i := range x {
			x[i] = float32(math.Sin(float64(s*i + 3)))
		}
		return x
	}
	const n = 140
	q, k, v := sample(n*a.D, 3), sample(n*640, 5), sample(n*640, 7)
	for _, p := range kvPlans(nil) {
		y := kvAttn(a, p.K[1], p.V[1], slices.Clone(q), slices.Clone(k), slices.Clone(v))
		// A second tile already contains future tokens. Changing their values
		// must not affect any previous result.
		qq, kk, vv := slices.Clone(q), slices.Clone(k), slices.Clone(v)
		clear(qq[133*a.D:])
		clear(kk[133*640:])
		clear(vv[133*640:])
		z := kvAttn(a, p.K[1], p.V[1], qq, kk, vv)
		if !slices.Equal(y[:133*a.D], z[:133*a.D]) {
			t.Fatal("future tokens visible", p.Name)
		}
		if p.Name == "bf16" {
			r := newKV(a, n)
			var old []float32
			for i := 0; i < n; i += 128 {
				end := min(n, i+128)
				old = append(old, r.cacheAttention(0, slices.Clone(q[i*a.D:end*a.D]), slices.Clone(k[i*640:end*640]), v[i*640:end*640])...)
				r.used = end
			}
			for i, z := range old {
				if !(math.Abs(float64(y[i]-z)) < 2e-6) {
					t.Fatal("BF16 differs from reference", i, y[i], z)
				}
			}
		}
	}
}
func TestKVParseScore(t *testing.T) {
	x := kvGuestPoint("P 16 278 278 417269d1 417269d1 3ffbef1e99b82589", 16, 278)
	if x.Best != 278 || x.Target != 278 || math.Abs(x.NLL-math.Log(math.Float64frombits(0x3ffbef1e99b82589))) > 1e-12 {
		t.Fatal(x)
	}
}

func TestKVRejectBadScores(t *testing.T) {
	for _, line := range []string{
		"P 15 278 278 417269d1 417269d1 3ffbef1e99b82589",
		"P 16 279 278 417269d1 417269d1 3ffbef1e99b82589",
		"P 16 278 278 417269d1 417269d0 3ffbef1e99b82589",
		"P 16 278 312 417269d1 417269d2 3ffbef1e99b82589",
		"P 16 278 278 417269d1 417269d1 3ffbef1e99b82589 extra",
		"P 16 278 278 417269d1 417269d1 7ff8000000000000",
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("bad prediction accepted: %s", line)
				}
			}()
			kvGuestPoint(line, 16, 278)
		}()
	}
}

func TestKVPairedMeasures(t *testing.T) {
	ref := []kvPoint{{1, 1, 0}, {2, 3, 2}, {4, 2, 4}, {5, 5, 1}}
	test := []kvPoint{{1, 2, 3}, {2, 2, 1}, {4, 3, 5}, {5, 5, 1}}
	m := kvMeasure(test, ref)
	if m.n != 4 || m.same != 1 || m.hit != 2 || m.lost != 1 || m.got != 1 || m.mean() != 2.5 || m.acc() != 50 {
		t.Fatal(m)
	}
	d := []kvDelta{{-1, 2}, {-1, 2}, {-1, 2}, {-1, 2}}
	lo, hi := kvBoot(d)
	if lo != d[0] || hi != lo {
		t.Fatal(lo, hi)
	}
	d = []kvDelta{{-1, 2}, {1, -2}}
	lo, hi = kvBoot(d)
	if lo != (kvDelta{-1, -2}) || hi != (kvDelta{1, 2}) {
		t.Fatal(lo, hi)
	}
}

func TestKVSingleWorkIntervals(t *testing.T) {
	z := kvRows{"bf16": {make([]kvPoint, kvPositions)}}
	var table kvTable
	kvPair(&table, "qemu", kvSegments[1], kvFixed("bf16", 16, 16), "bf16", z)
	row, err := csv.NewReader(&table.Buffer).Read()
	if err != nil || len(row) != 25 {
		t.Fatal(row, err)
	}
	for _, col := range []int{9, 10, 13, 14, 18, 19} {
		if row[col] != "" {
			t.Fatalf("unexpected interval in column %d: %q", col, row[col])
		}
	}
	if row[5] != "1" || row[12] != "0.0000000000" || row[21] != "100.0000000000" {
		t.Fatal("missing or incorrect point estimates", row)
	}
}

func TestKVAlignedReset(t *testing.T) {
	seq := make([]kvPoint, kvPositions)
	for i := range seq {
		seq[i].Target = i + 1
	}
	for _, r := range kvSegments {
		full := kvRange(seq, r)
		if full[0].Target != r.first || full[len(full)-1].Target != r.last {
			t.Fatal("off by one", r)
		}
		if r.first > 1024 && !slices.Equal(full, kvRange(seq[1024:], r)) {
			t.Fatal("wrong target overlap", r)
		}
	}
}

func TestKVEffectsSeparateLabelBias(t *testing.T) {
	var scores [4][4]float64
	for i := range 4 {
		scores[i] = [4]float64{42, 3, -4, 7}
	}
	if pos, tie, total := kvEffects(scores); pos != 0 || tie != 6 || total != 0 {
		t.Fatal(pos, tie, total)
	}
	for i := range 4 {
		scores[i][i] += 0.5
	}
	if pos, tie, total := kvEffects(scores); pos != 6 || tie != 0 || total != 6 {
		t.Fatal(pos, tie, total)
	}
	for i := range 4 {
		scores[i][i] -= 1
	}
	if pos, tie, total := kvEffects(scores); pos != 0 || tie != 0 || total != -6 {
		t.Fatal(pos, tie, total)
	}
}
