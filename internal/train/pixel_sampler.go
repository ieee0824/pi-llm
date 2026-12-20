//go:build pixelsampler && cgo

package train

/*
#include "../../exponential.h"
#include "../../pixel_sample.h"
*/
import "C"

type pixelSampling struct {
	name        string
	temperature float32
	k           int
	penalty     float32
}

type sampleState struct{ state C.PixelSampler }

func (s *sampleState) start(seed uint32) {
	C.pixel_start(&s.state, C.uint(seed))
}

func (s *sampleState) pick(scores []float32, p pixelSampling, suffix bool) int {
	ptr := (*C.float)(&scores[0])
	if suffix {
		C.pixel_suffix(&s.state, ptr)
	}
	return int(C.pixel_pick(&s.state, ptr, C.int(len(scores)), C.float(p.temperature), C.int(p.k), C.float(p.penalty)))
}

func (p pixelSampling) generate(m *model, c pixelCodec, prompt string, seed uint32, n int) string {
	return p.continueText(m, c, prompt, seed, n, false, false)
}

// Rebuild all four sweeps from the last eight inputs. Even offsets
// preserve the alternating update parity, including byte fallback.
func pushWindow(d *pixelDecoder, history []symbol, local bool) (*pixelDecoder, vec) {
	if local && d.pos == 16 {
		d = decoder(d.m, d.c)
		for _, z := range history[len(history)-9 : len(history)-1] {
			d.push(z)
		}
	}
	return d, d.push(history[len(history)-1])
}

func (p pixelSampling) continueText(m *model, c pixelCodec, prompt string, seed uint32, n int, local, suffix bool) string {
	var s sampleState
	s.start(seed)
	d := decoder(m, c)
	var h vec
	history := c.encode(prompt)
	for j := range history {
		d, h = pushWindow(d, history[:j+1], local)
	}
	out := make([]rune, n)
	t := &tape{eval: true}
	for i := range out {
		scores := t.linear(m.emb, h).x[256:]
		id := s.pick(scores, p, suffix)
		out[i] = c.letters[id]
		if i+1 < n {
			history = append(history, symbol{256 + id, -1, -1, -1})
			d, h = pushWindow(d, history, local)
		}
	}
	return string(out)
}
