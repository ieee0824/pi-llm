package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

const nucSmallSize = qwen.Size - qwen.Weights/qwen.G*2

// The size is only a key into this allowlist. Check the entire header too.
func nucProfile(size int64) (qwen.Profile, bool) {
	for _, p := range []qwen.Profile{qwen.Coder05, qwen.Coder15, qwen.Coder3} {
		if size == int64(p.Size()) || size == int64(p.CompactSize()) {
			return p, true
		}
	}
	return 0, false
}

func nucHeader(size int64) []byte {
	p, ok := nucProfile(size)
	if !ok {
		return nil
	}
	b := p.ArchiveHeader()
	if size == int64(p.CompactSize()) {
		b[8] = 'B'
		qwen.LE.PutUint32(b[12:], uint32(size))
	}
	return b
}

// Use the same descriptor for validation and sending. In particular, don't
// read an unbounded stream or allocate according to an on-disk size field.
func nucOpenModel(path string) (*os.File, int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, "", err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, "", err
	}
	want := nucHeader(fi.Size())
	b := make([]byte, qwen.Header)
	if !fi.Mode().IsRegular() || want == nil {
		f.Close()
		return nil, 0, "", errors.New("expected a QW41 or QW4B model of the exact size")
	}
	if _, err = f.ReadAt(b, 0); err != nil || !bytes.Equal(b, want) {
		f.Close()
		return nil, 0, "", errors.New("invalid QW41 or QW4B header")
	}
	return f, fi.Size(), string(b[5:9]), nil
}

type nucScaleStats struct {
	n         int
	sum, peak float64
}

// Round to nearest, ties to even. Unlike IEEE binary16, BF16 has the
// original exponent range. Check both input and rounded result for overflow.
func (s *nucScaleStats) round(bits uint32) (uint16, error) {
	b := uint16((bits + 0x7fff + ((bits >> 16) & 1)) >> 16)
	if bits&0x7f800000 == 0x7f800000 || b&0x7f80 == 0x7f80 {
		return 0, errors.New("non-finite scale")
	}
	d := math.Abs(float64(math.Float32frombits(bits)) - float64(math.Float32frombits(uint32(b)<<16)))
	s.sum += d
	s.peak = max(s.peak, d)
	s.n++
	return b, nil
}

// Layout lists scale planes in file order including the three adjacent QKV
// planes. All bytes between scale planes (vectors and codes) pass unchanged.
func nucCompress(p qwen.Profile, src io.Reader, dst io.Writer) (nucScaleStats, error) {
	var stats nucScaleStats
	var buf [64 << 10]byte
	if _, err := io.ReadFull(src, buf[:qwen.Header]); err != nil || !bytes.Equal(buf[:qwen.Header], p.ArchiveHeader()) {
		return stats, errors.New("expected QW41 source")
	}
	if _, err := dst.Write(nucHeader(int64(p.CompactSize()))); err != nil {
		return stats, err
	}
	offset := qwen.Header
	for _, t := range p.Layout() {
		if t.Cols == 0 {
			continue
		}
		if t.Scales < offset {
			return stats, errors.New("overlapping scale planes")
		}
		if _, err := io.CopyN(dst, src, int64(t.Scales-offset)); err != nil {
			return stats, err
		}
		size := t.Rows * t.Cols / qwen.G * 4
		offset = t.Scales + size
		for size > 0 {
			n := min(size, len(buf))
			if _, err := io.ReadFull(src, buf[:n]); err != nil {
				return stats, err
			}
			for i := 0; i < n; i += 4 {
				b, err := stats.round(qwen.LE.Uint32(buf[i:]))
				if err != nil {
					return stats, fmt.Errorf("%s: %w", t.Key, err)
				}
				qwen.LE.PutUint16(buf[i/2:], b)
			}
			if _, err := dst.Write(buf[:n/2]); err != nil {
				return stats, err
			}
			size -= n
		}
	}
	if offset != p.Size() || stats.n != p.Weights()/qwen.G {
		return stats, errors.New("wrong scale count")
	}
	return stats, nil
}

func nucPack(args []string, out, status io.Writer) error {
	set := flag.NewFlagSet("pillm nuc pack", flag.ContinueOnError)
	set.SetOutput(status)
	dest := set.String("out", "", "new QW4B file (BF16 scales)")
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *dest == "" || set.NArg() > 1 {
		return errors.New("usage: pillm nuc pack --out NEW.sfm [QW41.sfm]")
	}
	path := nucModel
	if set.NArg() == 1 {
		path = set.Arg(0)
	}
	f, size, name, err := nucOpenModel(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if name != "QW41" {
		return errors.New("pack needs a QW41 source")
	}
	target, err := os.OpenFile(*dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	p, _ := nucProfile(size)
	stats, err := nucCompress(p, f, target)
	if err = errors.Join(err, target.Close()); err != nil {
		os.Remove(*dest)
		return err
	}
	fmt.Fprintf(out, "QW41 %d -> QW4B %d bytes (-%.4f%%) scales=%d mae=%.12g max=%.12g\n", p.Size(), p.CompactSize(), 100.0*float64(p.Size()-p.CompactSize())/float64(p.Size()), stats.n, stats.sum/float64(stats.n), stats.peak)
	return nil
}
