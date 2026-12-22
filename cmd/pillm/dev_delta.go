package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
)

// Identical SFM2 frames may start at different offsets when a previous
// layer's quantization changes. Only compare complete records, including
// their length and group. Nonmatching bytes always use the literal path.
type devDeltaPlan struct {
	spans                    []devSpan // id is the byte offset in the immutable SD archive
	frames, matching, reused uint32
}

type devPart struct{ off, n uint32 }

func devSFMParts(f io.ReaderAt, size uint32) ([]devPart, error) {
	if size < 9 || size > devModelLimit {
		return nil, fmt.Errorf("bad SFM2 size %d", size)
	}
	var h [9]byte
	if _, err := f.ReadAt(h[:], 0); err != nil {
		return nil, err
	}
	header := binary.LittleEndian.Uint32(h[5:])
	if string(h[:5]) != "SFM2\x64" || header == 0 || header >= 1<<24 || header > size-9 {
		return nil, fmt.Errorf("invalid SFM2 index")
	}
	off := 9 + header
	parts := []devPart{{0, off}}
	for i := 0; i < 339; i++ {
		if size-off < 6 {
			return nil, fmt.Errorf("short frame %d", i)
		}
		if _, err := f.ReadAt(h[:6], int64(off)); err != nil {
			return nil, err
		}
		n := binary.LittleEndian.Uint32(h[:])
		if n == 0 || n > size-off-6 {
			return nil, fmt.Errorf("invalid frame length at %d", i)
		}
		parts = append(parts, devPart{off, 6 + n})
		off += 6 + n
	}
	if off != size {
		return nil, fmt.Errorf("trailing SFM2 data")
	}
	return parts, nil
}

func planDevDelta(base, target io.ReaderAt, baseBytes, targetBytes uint32) (devDeltaPlan, error) {
	var plan devDeltaPlan
	src, err := devSFMParts(base, baseBytes)
	if err != nil {
		return plan, fmt.Errorf("SD reference: %w", err)
	}
	dst, err := devSFMParts(target, targetBytes)
	if err != nil {
		return plan, fmt.Errorf("new model: %w", err)
	}
	x, y := make([]byte, 128<<10), make([]byte, 128<<10)
	var run devSpan
	flush := func() {
		if run.n >= devChunk {
			plan.spans = append(plan.spans, run)
			plan.reused += run.n
		}
		run = devSpan{}
	}
	for i, a := range src {
		b := dst[i]
		if a.n != b.n {
			flush()
			continue
		}
		crc := run.crc
		same := true
		for off := uint32(0); off < a.n; {
			n := min(uint32(len(x)), a.n-off)
			if _, err := base.ReadAt(x[:n], int64(a.off+off)); err != nil {
				return devDeltaPlan{}, err
			}
			if _, err := target.ReadAt(y[:n], int64(b.off+off)); err != nil {
				return devDeltaPlan{}, err
			}
			if !bytes.Equal(x[:n], y[:n]) {
				same = false
				break
			}
			crc = crc32.Update(crc, crc32.IEEETable, y[:n])
			off += n
		}
		if !same {
			flush()
			continue
		}
		if i != 0 {
			plan.frames++
		}
		plan.matching += b.n
		if run.n == 0 {
			run.off, run.id = b.off, a.off
		}
		run.n += b.n
		run.crc = crc
	}
	flush()
	return plan, nil
}

// Cap each card read so the host sees a receipt at least every few MiB.
// This also bounds the literal prefix required on a resume that falls
// inside a reference. Offsets in both arrays increase monotonically.
const devSeedLimit = 2 << 20

func (p devDeltaPlan) requests(target io.ReaderAt) ([]devSpan, error) {
	var result []devSpan
	for _, span := range p.spans {
		if span.n <= devSeedLimit {
			result = append(result, span)
			continue
		}
		for rem := span.n; rem != 0; {
			n := min(uint32(devSeedLimit), rem)
			start := span.n - rem
			h := crc32.NewIEEE()
			if _, err := io.CopyN(h, io.NewSectionReader(target, int64(span.off+start), int64(n)), int64(n)); err != nil {
				return nil, err
			}
			result = append(result, devSpan{span.off + start, span.id + start, n, h.Sum32()})
			rem -= n
		}
	}
	return result, nil
}

func devDelta(w io.Writer, target io.ReaderAt, size uint32) ([]devSpan, error) {
	base, e := openDevModel(devModelPath, devID{saraBytes, 0x96b9bf49})
	if e != nil {
		return nil, fmt.Errorf("local copy of original MODEL.SFM: %w", e)
	}
	defer base.Close()
	p, e := planDevDelta(base, target, saraBytes, size)
	if e != nil {
		return nil, e
	}
	spans, e := p.requests(target)
	if e != nil {
		return nil, e
	}
	fmt.Fprintf(w, "delta frames=%d/339 spans=%d reads=%d sd=%d usb=%d\n", p.frames, len(p.spans), len(spans), p.reused, size-p.reused)
	return spans, nil
}
