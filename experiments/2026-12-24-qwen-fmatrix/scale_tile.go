//go:build qwf

package main

import (
	"fmatrix"
	"fmt"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The input is the *already rounded* trial, never the original FP32 model.
// The lower 16 bits are all zero. Split high bits into a coarse predictor
// and optional signed corrections. The correction count can differ from
// the selection count if both roundings coincide.
func packScaledTrial(sc []byte, m, k int, mode precision, stats *archiveResult) []byte {
	cols := k / q.G
	coarse := make([]byte, len(sc))
	var patch []float32
	if mode.Percent != 0 {
		patch = make([]float32, m*cols)
	}
	for i := range m * cols {
		v := q.LE.Uint32(sc[i*4:])
		must(v&65535 == 0, "inexact FP32 multiplier")
		base := nearestBits(v, mode.Fraction)
		q.LE.PutUint32(coarse[i*4:], base)
		d := int(v>>16) - int(base>>16)
		if d != 0 {
			must(patch != nil && d >= -127 && d <= 127, "invalid residual")
			patch[i] = float32(byte(int8(d)))
			stats.Changes++
		}
	}
	encoded := bestScales(coarse, k)
	// All three predictor forms start with the same two zero byte planes.
	out := []byte{encoded[0]}
	out = append(out, encoded[1+len(coarse)/2:]...)
	if patch == nil {
		return out
	}
	rhs := make([]float32, cols)
	packed, ok := fmatrix.PackTileBytes(patch, rhs, m, cols, 1, 128, false)
	must(ok, "FMatrix scale corrections")
	buf := make([]float32, len(patch))
	packed.Unpack(buf, rhs)
	must(slices.Equal(buf, patch), "scale correction unpack failure")
	body := packed.AppendTo(nil)[:packed.LeftBytes()]
	stats.Corrections += 4 + len(body)
	return append(append(q.LE.AppendUint32(nil, uint32(len(out))), out...), body...)
}
func unpackScaledTrial(sc, p []byte, m, k int, patch bool) {
	var corrections []byte
	if patch {
		n := int(q.LE.Uint32(p))
		p = p[4:]
		corrections = p[n:]
		p = p[:n]
	}
	b := make([]byte, len(sc)/2+1, len(sc)/2+len(p))
	b[0] = p[0]
	b = append(b, p[1:]...)
	recoverScales(sc, b, k)
	if patch {
		unpackTiles(corrections, m, k/q.G, func(i int, v byte) {
			off := i*4 + 2
			x := int(q.LE.Uint16(sc[off:])) + int(int8(v))
			must(x >= 0 && x <= 65535, "correction overflow")
			q.LE.PutUint16(sc[off:], uint16(x))
		})
	}
}

type curveEntry struct {
	Mode  precision
	Trial trial
	File  archiveResult
}

func measurePrecision() {
	var results []precisionResult
	readStudy("scale-dev", &results)
	must(len(results) == len(settings()), "complete precision dev first")
	base := original()
	var all []curveEntry
	var best int
	for i, r := range results {
		must(r.Mode == settings()[i], "unexpected setting")
		b := precisionModel(base, r)
		file := compressProfile(b, "peak-"+r.Mode.label(), enumPeak, true, &r.Mode)
		must(file.ModelSHA == r.Trial.ModelSHA, "wrong scale model")
		fmt.Printf("  %s sparse %d B (%d entries), development pass=%v\n", r.Mode.label(), file.Corrections, file.Changes, r.Trial.Passed)
		all = append(all, curveEntry{r.Mode, r.Trial, file})
		save("scale-curve.json", all)
		if r.Trial.Passed && (!all[best].Trial.Passed || file.Bytes < all[best].File.Bytes) {
			best = i
		}
	}
	r := results[best]
	got := compressProfile(precisionModel(base, r), "smart-"+r.Mode.label(), smart, true, &r.Mode)
	if got.Bytes > all[best].File.Bytes {
		got = all[best].File
	}
	save("locked-scale.json", decision{r.Trial, got, r.Trial.Passed})
	fmt.Printf("frozen %s %d B eligible %v\n", r.Trial.Name, got.Bytes, r.Trial.Passed)
}
func checkPrecision() {
	questionLists()
	var d decision
	readStudy("locked-scale", &d)
	heldout("scale", d, freshScale, freeScale)
}
