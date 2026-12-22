//go:build sarafm

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// The input is the CLI's private SFM2 snapshot. Never open the original
// model or a pre-existing bank for writing. The guest rechecks PACK_INFO.
func simPackedBanks(a *archive, layout string, bits, workers int) (*packDigest, []byte, []byte) {
	require(a.bytes > 0 && a.bytes <= packLowLimit, "archive outside simulator RAM")
	d := newPackDigest(int(a.bytes))
	d.direct, d.minBits = layout != "q4", bits
	low, high := make([]byte, packLowLimit), make([]byte, packHighLimit)
	_, err := a.w.file.ReadAt(low[:a.bytes], 0)
	check(err)
	d.emit = func(pos, tail int, first, rest, scales []byte) {
		end := pos + len(first)
		require(end+len(scales) <= int(a.bytes), "local span outside model")
		copy(low[pos:end], first)
		copy(low[end:end+len(scales)], scales)
		if len(rest) == 0 {
			return
		}
		if tail >= packLowLimit {
			off := tail - packLowLimit
			require(off+len(rest) <= len(high), "upper spill")
			copy(high[off:], rest)
		} else {
			require(tail >= int(a.bytes) && tail+len(rest) <= len(low), "lower spill")
			copy(low[tail:], rest)
		}
	}
	// Decode independent frames concurrently, but commit only in inference
	// order. The queue caps live frame buffers even if a large frame delays
	// everything behind it. Only this goroutine writes d or the RAM banks.
	type item struct {
		frame pieceAt
		raw   []byte
		q     logical
		done  chan struct{}
	}
	pending := make([]*item, 0, workers)
	commit := func() {
		job := pending[0]
		<-job.done
		if job.raw != nil {
			d.skip(job.raw)
		} else {
			d.frame(job.frame, job.q)
		}
		copy(pending, pending[1:])
		pending[len(pending)-1] = nil
		pending = pending[:len(pending)-1]
	}
	decode := func(job *item, plain bool) {
		f := job.frame
		if plain {
			job.raw = a.read(f)
		} else {
			g := f.g
			if g < 0 {
				g = f.a.k
			}
			require(g > 0 && f.a.m*f.a.k <= 4096*1280, "invalid linear tile")
			job.q = unentropy(a.read(f), f.a.m, f.a.k, g)
		}
		close(job.done)
	}
	visitZeroTensors(a, func(key string, m, k int) {
		a.w.validateShape(key, m, k)
		for _, f := range a.frames[key] {
			if len(pending) == workers {
				commit()
			}
			job := &item{frame: f, done: make(chan struct{})}
			pending = append(pending, job)
			plain := key == emb || f.g == 0
			if workers == 1 {
				decode(job, plain)
			} else {
				go decode(job, plain)
			}
		}
	})
	for len(pending) > 0 {
		commit()
	}
	d.emit = nil
	if !d.fits() || d.high == 0 {
		return d, nil, nil
	}
	return d, low[:d.low], high[:d.high]
}

func simPack(args []string) {
	require(len(args) == 2, "sim-pack <private directory> <layout>")
	dir, layout := args[0], args[1]
	require(layout == "q4" || layout == "q4x16" || layout == "q4bits", "need packed kernel")
	a := loadArchive(filepath.Join(dir, "model.sfm"), root, 0)
	defer a.close()
	bits := 0
	if layout == "q4bits" {
		bits = 4
	}
	workers := min(4, runtime.GOMAXPROCS(0))
	if count := os.Getenv("SARA_SIM_WORKERS"); count != "" {
		workers = iOf(count)
		require(1 <= workers && workers <= 4, "SARA_SIM_WORKERS must be 1..4")
	}
	d, low, high := simPackedBanks(a, layout, bits, workers)
	if low == nil && bits == 4 {
		// Same preference as zeroIndex: try two-bit offsets only if
		// four-bit offsets cannot fit in the two reserved regions.
		d, low, high = simPackedBanks(a, layout, 2, workers)
	}
	require(len(low) > 0 && len(high) > 0, "model exceeds simulator banks")
	write := func(name string, data []byte) {
		f, e := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		check(e)
		n, e := f.Write(data)
		closed := f.Close()
		check(e)
		check(closed)
		require(n == len(data), "truncated RAM bank")
	}
	write("bank-low.bin", low)
	write("bank-high.bin", high)
	fmt.Printf("SIM %d %d %08x\n", len(low), len(high), d.crc.Sum32())
}

func init() { actions["sim-pack"] = simPack }
