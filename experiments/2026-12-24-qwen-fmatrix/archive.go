//go:build qwf

package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	csr = iota
	tile
	fmANS
	mask4
	mix4
	flat4
	ans4
	split4
	ctx4
	ctxSplit
	pair4
	enumZero
	enumPeak
	enumBoth
	enumCond
	smart
	literal4
)

var names = []string{"csr", "tile", "fm", "mask", "mix", "raw", "ans", "split", "ctx", "ctxsplit", "pair", "zero", "peak", "both", "conditional", "smart", "literal"}

func method(name string) int {
	i := slices.Index(names, name)
	must(i >= 0, "unknown code mode "+name)
	return i
}

type byteCost struct{ Codes, Scales int }
type archiveResult struct {
	Name, ModelSHA, ArchiveSHA     string
	Bytes, Blocks, Other, Overhead int
	byteCost
	Parts        map[string]*byteCost
	BackrefBytes int            `json:",omitempty"`
	ReusedBlocks int            `json:",omitempty"`
	ReusedGroups int            `json:",omitempty"`
	Corrections  int            `json:",omitempty"`
	Changes      int            `json:",omitempty"`
	Choices      map[string]int `json:",omitempty"`
}

func packDigits(mode int, a []int8, m, k int, sc []byte) []byte {
	switch mode {
	case smart:
		var best []byte
		for _, codec := range []int{ctx4, enumPeak, enumCond, pair4} {
			stream := packDigits(codec, a, m, k, sc)
			if best == nil || 1+len(stream) < len(best) {
				best = append([]byte{byte(codec)}, stream...)
			}
		}
		return best
	case csr, tile, fmANS:
		return packOfficial(mode, a, m, k)
	case mask4, mix4:
		return packMask(a, mode == mix4)
	default:
		if mode >= enumZero {
			return packRare(mode, a, k, sc)
		}
		return packANS(mode, a, m, k, sc)
	}
}

func unpackDigits(mode int, p []byte, m, k int, sc []byte) []int8 {
	switch mode {
	case csr, tile, fmANS:
		return unpackOfficial(mode, p, m, k)
	case smart:
		codec := int(p[0])
		must(codec == ctx4 || codec == enumPeak || codec == enumCond || codec == pair4, "bad selector")
		return unpackDigits(codec, p[1:], m, k, sc)
	case mask4, mix4:
		return unpackMask(p, m*k, mode == mix4)
	default:
		if mode >= enumZero {
			return unpackRare(mode, p, m, k, sc)
		}
		return unpackANS(mode, p, m, k, sc)
	}
}

// Every stream contains the exact QW41 header and SHA-256. Block sizes and
// matrix order are fixed by QFC1. Each matrix block has a pair of u32 sizes.
// A footer covers the encoded stream including directory fields.
func compressFile(b []byte, base string, mode int, compact bool) archiveResult {
	return compressProfile(b, base, mode, compact, nil)
}
func compressProfile(b []byte, base string, mode int, compact bool, round *precision) archiveResult {
	start := time.Now()
	var refs []uint32
	if mode == literal4 {
		must(round == nil && compact, "literal requires compact lossless mode")
		refs, _ = makeRefs(b)
		mode = smart
	}
	file := path(base + ".qfc")
	out, err := os.Create(file + ".part")
	check(err)
	w := bufio.NewWriterSize(out, 1<<20)
	h := sha256.New()
	enc := io.MultiWriter(w, h)
	sum := sha256.Sum256(b)
	info := archiveResult{Name: base, ModelSHA: fmt.Sprintf("%x", sum), Parts: map[string]*byteCost{}}
	put := func(x []byte) { _, err := enc.Write(x); check(err); info.Bytes += len(x) }
	head := []byte{'Q', 'F', 'C', '1', byte(mode), 0}
	if compact {
		head[5] = 1
		if mode == smart {
			head[5] = 2
			info.Choices = map[string]int{}
		}
	}
	if round != nil {
		must(compact, "need compact scale profile")
		head[5] = 3
		if round.Percent != 0 {
			head[5] = 4
		}
	}
	if refs != nil {
		head[4] = literal4
	}
	put(q.LE.AppendUint16(head, rowsPerBlock))
	put(sum[:])
	put(b[:q.Header])
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			p := b[t.Off:][:t.Rows*4]
			if compact {
				p = encodeVector(p)
			}
			put(p)
			info.Other += len(p)
			continue
		}
		key := role(t)
		if info.Parts[key] == nil {
			info.Parts[key] = &byteCost{}
		}
		blocks(b, t, func(r, m, k int, raw, sc []byte) {
			values := raw
			if mode != flat4 {
				values = packDigits(mode, codes(raw, m, k), m, k, sc)
			}
			mult := sc
			if round != nil {
				mult = packScaledTrial(sc, m, k, *round, &info)
				if mode == smart {
					info.Choices[names[values[0]]]++
				}
			} else if head[5] == 2 {
				mult = autoScales(sc, k)
				if refs != nil && t.Key == q.Emb {
					values, mult = packLiteral(r, m, k, raw, sc, refs, values, mult, &info)
				}
				info.Choices[names[values[0]]]++
				info.Choices[fmt.Sprintf("scales-%d", mult[0])]++
			} else if compact {
				mult = packScales(sc)
			}
			size := q.LE.AppendUint32(nil, uint32(len(mult)))
			put(q.LE.AppendUint32(size, uint32(len(values))))
			put(mult)
			put(values)
			info.Blocks++
			info.Codes += len(values)
			info.Scales += len(mult)
			info.Parts[key].Codes += len(values)
			info.Parts[key].Scales += len(mult)
		})
	}
	_, err = w.Write(h.Sum(nil))
	check(err)
	info.Bytes += sha256.Size
	check(w.Flush())
	check(out.Close())
	info.Overhead = info.Bytes - info.Codes - info.Scales - info.Other
	stat, err := os.Stat(file + ".part")
	check(err)
	must(stat.Size() == int64(info.Bytes), "size mismatch")
	packed := time.Since(start)
	restored, hash := decompressFile(file + ".part")
	must(bytes.Equal(restored, b), "full QW41 roundtrip")
	info.ArchiveSHA = hash
	check(os.Rename(file+".part", file))
	save(base+".json", info)
	fmt.Printf("%-19s %11d B  saved %+8.4f%%  codes %10d scales %8d other %6d dir %5d  exact  pack %.2fs unpack+check %.2fs\n",
		base, info.Bytes, 100*(1-float64(info.Bytes)/float64(q.Size)), info.Codes, info.Scales, info.Other, info.Overhead, packed.Seconds(), (time.Since(start) - packed).Seconds())
	return info
}

func decompressFile(file string) ([]byte, string) {
	in, err := os.Open(file)
	check(err)
	defer in.Close()
	h, full := sha256.New(), sha256.New()
	r := bufio.NewReaderSize(io.TeeReader(in, full), 1<<20)
	read := func(p []byte) { _, e := io.ReadFull(r, p); check(e); h.Write(p) }
	get := func(n int) []byte { p := make([]byte, n); read(p); return p }
	head := get(8)
	must(string(head[:4]) == "QFC1" && int(head[4]) < len(names) && head[5] <= 4 && q.LE.Uint16(head[6:]) == rowsPerBlock, "QFC header")
	mode, compact := int(head[4]), head[5] != 0
	wanted := get(sha256.Size)
	if mode == literal4 {
		must(head[5] == 2, "bad literal profile")
		mode = smart
	}
	b := make([]byte, q.Size)
	read(b[:q.Header])
	must(bytes.Equal(q.ArchiveHeader(), b[:q.Header]), "QW41 header")
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			dst := b[t.Off:][:t.Rows*4]
			if compact {
				decodeVector(dst, get(t.Rows*2))
			} else {
				read(dst)
			}
			continue
		}
		blocks(b, t, func(r, m, k int, raw, sc []byte) {
			sz := get(8)
			l1, l2 := int(q.LE.Uint32(sz)), int(q.LE.Uint32(sz[4:]))
			must(l1 > 0 && l1 <= len(sc)*2+4096 && l2 > 0 && l2 <= 4*m*k+(1<<16), "invalid block lengths")
			if head[5] >= 3 {
				unpackScaledTrial(sc, get(l1), m, k, head[5] == 4)
			} else if head[5] == 2 {
				data := get(l1)
				if head[4] == literal4 && t.Key == q.Emb && data[0] == 3 {
					storeCodes(raw, unpackLiteral(b, t, r, m, k, sc, data[1:], get(l2)), m, k)
					return
				}
				undoAutoScales(sc, data, k)
			} else if compact {
				unpackScales(sc, get(l1))
			} else {
				must(l1 == len(sc), "scales")
				read(sc)
			}
			if mode == flat4 {
				must(l2 == len(raw), "flat")
				read(raw)
			} else {
				storeCodes(raw, unpackDigits(mode, get(l2), m, k, sc), m, k)
			}
		})
	}
	var trailer [sha256.Size]byte
	_, err = io.ReadFull(r, trailer[:])
	check(err)
	_, err = r.ReadByte()
	must(err == io.EOF && bytes.Equal(trailer[:], h.Sum(nil)), "archive checksum or length mismatch")
	got := sha256.Sum256(b)
	must(bytes.Equal(got[:], wanted), "model checksum mismatch")
	return b, fmt.Sprintf("%x", full.Sum(nil))
}
func packMany(args []string) {
	must(len(args) >= 2, "pack raw|compact NAME ...")
	compact := args[0] == "compact"
	must(compact || args[0] == "raw", "expected raw or compact")
	suffix := ""
	if compact {
		suffix = "-compact"
	}
	b := original()
	for _, key := range args[1:] {
		compressFile(b, key+suffix, method(key), compact)
	}
}
func restore(args []string) {
	must(len(args) == 2, "restore INPUT.qfc OUTPUT.sfm")
	b, sum := decompressFile(args[0])
	out, err := os.OpenFile(args[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	check(err)
	_, err = out.Write(b)
	check(err)
	check(out.Close())
	fmt.Printf("archive %s -> model %x (%d B)\n", sum, sha256.Sum256(b), len(b))
}
