//go:build qwf

package main

import (
	"bytes"
	"fmt"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Upper 15 bits of the absolute value are monotone on finite FP32. Store
// differences modulo 2^15. The sign stays in its original high bit.
// Decoding needs no floating-point operations or model-dependent constants.
func scaleDiff(sc []byte, k int, rows bool) []byte {
	width := k / q.G
	n := len(sc) / 4
	m := n / width
	mean := make([]int, width)
	out := make([]byte, 2*n, len(sc))
	upper := func(i int) int { return int(q.LE.Uint16(sc[i*4+2:])) }
	for i := range n {
		mean[i%width] += upper(i) & 32767
		copy(out[2*i:2*i+2], sc[i*4:])
	}
	for j, v := range mean {
		mean[j] = (v + m/2) / m
		out = q.LE.AppendUint16(out, uint16(mean[j]))
	}
	err := make([]int8, m)
	if rows {
		for r := range m {
			d := 0
			for j, c := range mean {
				d += (upper(r*width+j) & 32767) - c
			}
			err[r] = int8(max(-128, min(127, (d/width+8)>>4)))
		}
		out = stream(out, err, 256)
	}
	a, b := make([]int8, n), make([]int8, n)
	for i := range n {
		v := upper(i)
		d := (v - mean[i%width] - 16*int(err[i/width]) + 128) & 32767
		a[i] = int8(d)
		b[i] = int8((d >> 8) | ((v >> 8) & 128))
	}
	out = stream(out, a, 256)
	return stream(out, b, 256)
}
func undoDiff(sc, p []byte, k int, rows bool) {
	width := k / q.G
	n := len(sc) / 4
	mean := make([]int, width)
	for i := range n {
		copy(sc[i*4:i*4+2], p[2*i:])
	}
	p = p[2*n:]
	for j := range mean {
		mean[j] = int(q.LE.Uint16(p))
		p = p[2:]
	}
	err := make([]int8, n/width)
	if rows {
		err = pop(&p, n/width, 256)
	}
	a, b := pop(&p, n, 256), pop(&p, n, 256)
	for i := range n {
		d := int(byte(a[i])) + 256*int(byte(b[i])&127)
		v := (d + mean[i%width] + 16*int(err[i/width]) - 128) & 32767
		q.LE.PutUint16(sc[i*4+2:], uint16(v)|uint16(byte(b[i])&128)<<8)
	}
	must(len(p) == 0, "trailing scale data")
}
func scaleCandidates(sc []byte, k int) [3][]byte {
	return [3][]byte{packScales(sc), scaleDiff(sc, k, false), scaleDiff(sc, k, true)}
}
func bestScales(sc []byte, k int) []byte {
	options := scaleCandidates(sc, k)
	pick := 0
	for i, c := range options {
		if len(c) < len(options[pick]) {
			pick = i
		}
	}
	return append([]byte{byte(pick)}, options[pick]...)
}
func recoverScales(sc, p []byte, k int) {
	must(p[0] < 3, "unknown scale codec")
	if p[0] == 0 {
		unpackScales(sc, p[1:])
		return
	}
	undoDiff(sc, p[1:], k, p[0] == 2)
}
func compareScales(b []byte) {
	var total, pick [3]int
	minBytes := 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		blocks(b, t, func(r, m, k int, raw, sc []byte) {
			options := scaleCandidates(sc, k)
			best := 0
			for i, c := range options {
				tmp := make([]byte, len(sc))
				recoverScales(tmp, append([]byte{byte(i)}, c...), k)
				must(bytes.Equal(tmp, sc), "bad scale predictor")
				total[i] += len(c)
				if len(c) < len(options[best]) {
					best = i
				}
			}
			minBytes += 1 + len(options[best])
			pick[best]++
		})
	}
	fmt.Println("scales: byte planes, col, col + row", total, "best incl tags", minBytes, "blocks", pick)
}

// A high bit on the predictor indicates two entirely zero low byte planes.
// This optimization is independent of how a particular model was obtained.
func lowZero(sc []byte) bool {
	for i := 0; i < len(sc); i += 4 {
		if q.LE.Uint16(sc[i:]) != 0 {
			return false
		}
	}
	return true
}
func autoScales(sc []byte, k int) []byte {
	p := bestScales(sc, k)
	if lowZero(sc) {
		return append([]byte{p[0] | 128}, p[1+len(sc)/2:]...)
	}
	return p
}
func undoAutoScales(sc, p []byte, k int) {
	if p[0]&128 != 0 {
		z := make([]byte, 1+len(sc)/2, len(sc)/2+len(p))
		z[0] = p[0] & 127
		p = append(z, p[1:]...)
	}
	recoverScales(sc, p, k)
}
