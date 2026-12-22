package main

import (
	"fmt"
	"math"
)

// Exploratory reproduction of a single mismatch, not the GPU test oracle.
// Reuse only the selected code bytes. The input and 20 scales stay fixed.
type lineProbe struct {
	previous, current, audited [1280]byte
	scales                     [20]float32
}

func (p *lineProbe) capture(frame int, data []byte, m, k, groups int) {
	const row = 284
	if frame != 26 && frame != 28 && frame != 338 {
		return
	}
	if k != 1280 || m <= row {
		panic("shape")
	}
	w := data[row*k : (row+1)*k]
	switch frame {
	case 26:
		copy(p.previous[:], w)
	case 338:
		copy(p.audited[:], w)
	case 28:
		copy(p.current[:], w)
		if groups != 20*m {
			panic("scales")
		}
		for i := range p.scales {
			off := m*k + row*20 + i
			bits := uint32(data[off])<<16 | uint32(data[off+groups])<<24
			p.scales[i] = math.Float32frombits(bits) / 7
		}
	}
}
func (p *lineProbe) value(w [1280]byte) float32 {
	var y float32
	for j, s := range p.scales {
		v := 0
		for i, b := range w[64*j : 64*(j+1)] {
			t := 64*j + i
			v += (int(b) - 8) * ((t*17+t/7+3)%113 - 56)
		}
		y += float32((float32(v) / 64) * s)
	}
	return y
}
func (p *lineProbe) report() {
	const observed = 0x3d4ef52b
	target := float64(math.Float32frombits(observed))
	fmt.Printf("frame=28 row=284 host=%.10f gpu=%.10f\n", p.value(p.current), target)
	tests, matches := 0, 0
	// Power-of-two aligned replacements, taking data from a previous
	// frame, two constants, or the first/second preceding block.
	for size := 1; size <= 1280; size *= 2 {
		for start := 0; start+size <= 1280; start += size {
			for _, source := range []string{"zero", "eight", "26", "338", "back1", "back2"} {
				buf := p.current
				dest := buf[start : start+size]
				switch source {
				case "zero":
					clear(dest)
				case "eight":
					for i := range dest {
						dest[i] = 8
					}
				case "26":
					copy(dest, p.previous[start:])
				case "338":
					copy(dest, p.audited[start:])
				case "back1", "back2":
					i := start - size
					if source == "back2" {
						i -= size
					}
					if i < 0 {
						continue
					}
					copy(dest, p.current[i:])
				}
				tests++
				got := float64(p.value(buf))
				if math.Abs(got-target) < 2e-6 {
					matches++
					fmt.Printf("match source=%s offset=%d size=%d got=%.10f abs_diff=%.9g\n", source, start, size, got, math.Abs(got-target))
				}
			}
		}
	}
	fmt.Printf("replacement_tests=%d matches_within_2e-6=%d\n", tests, matches)
}
