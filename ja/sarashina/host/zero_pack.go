//go:build sarafm

// This command is built with the pinned Mac SFM2 experiment. It never
// writes logits, prompts or answers into the boot image.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
)

const (
	zeroDir     = "build/sarashina/zero"
	zeroBoot    = zeroDir + "/boot"
	zeroAssets  = zeroDir + "/assets"
	zeroModel   = outDir + "/iso-direct-vocab.sfm"
	zeroSHA     = "a90703bfdb67aa5abd88c9e0cab3beb405bcbc897110a9ba4580aa2d4fdc9306"
	zeroContext = 1024
	zeroBatch   = 16
)

func zeroHash(file, expected string) {
	f, err := os.Open(file)
	check(err)
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	check(err)
	require(fmt.Sprintf("%x", h.Sum(nil)) == expected, "wrong sha256: %s", file)
}

func zeroAsset(name string, buf []byte) {
	file := filepath.Join(zeroAssets, name)
	check(os.WriteFile(file+".part", buf, 0644))
	check(os.Rename(file+".part", file))
}

// Headerless little-endian tables. The original ID order and scores are
// retained. Only normal unigram pieces participate in the string lookup.
func zeroTokenizer(idx *bytes.Buffer, v textModel) {
	const slots = 1 << 18
	var names, offsets, scores, hashes []byte
	var table [slots]uint32
	for b, id := range v.bytes {
		require(id == 15+b, "fallback ID")
	}
	for id, name := range v.names {
		offsets = le.AppendUint32(offsets, uint32(len(names)))
		names = append(names, name...)
		p, ok := v.normal[name]
		scores = le.AppendUint32(scores, math.Float32bits(p.score))
		if !ok {
			continue
		}
		require(p.id == id && id > 0 && name != "", "token %d", id)
		h := uint32(2166136261)
		for i := 0; i < len(name); i++ {
			h = (h ^ uint32(name[i])) * 16777619
		}
		at := h & (slots - 1)
		for table[at] != 0 {
			at = (at + 1) & (slots - 1)
		}
		table[at] = uint32(id)
	}
	offsets = le.AppendUint32(offsets, uint32(len(names)))
	for _, id := range table {
		hashes = le.AppendUint32(hashes, id)
	}
	zeroAsset("names.bin", names)
	zeroAsset("offsets.bin", offsets)
	zeroAsset("scores.bin", scores)
	zeroAsset("hashes.bin", hashes)
	fmt.Fprintf(idx, "const MAX_PIECE:usize=%d;\nconst UNK:f32=f32::from_bits(%d);\n", v.longest, math.Float32bits(v.unk))
}

func zeroRope(w *weights) {
	var raw []byte
	for pos := range zeroContext {
		for j := range w.Head / 2 {
			sn, cs := math.Sincos(float64(pos) * math.Pow(w.Theta, -float64(j)/float64(w.Head/2)))
			raw = le.AppendUint32(raw, math.Float32bits(float32(sn)))
			raw = le.AppendUint32(raw, math.Float32bits(float32(cs)))
		}
	}
	zeroAsset("rope.bin", raw)
}

// A second checksum covers the *decoded* byte streams of each tile, so
// the guest's optional audit also checks tiles never used for embedding.
func zeroDecodedCRC(a *archive, f pieceAt) uint32 {
	b := a.read(f)
	if f.g == 0 {
		return crc32.ChecksumIEEE(b)
	}
	g := f.g
	if g < 0 {
		g = f.a.k
	}
	q := unentropy(b, f.a.m, f.a.k, g)
	h := crc32.NewIEEE()
	h.Write(q.codes)
	tmp := make([]byte, len(q.peaks))
	for _, shift := range []int{0, 8} {
		for i, p := range q.peaks {
			tmp[i] = byte(p >> shift)
		}
		h.Write(tmp)
	}
	return h.Sum32()
}

func zeroIndex(idx *bytes.Buffer, a *archive) {
	seen := map[string]bool{}
	frames := 0
	fmt.Fprintln(idx, "static FRAMES:[Frame;339]=[")
	add := func(key string, m, k int) {
		require(!seen[key] && len(a.frames[key]) > 0, "missing/duplicate %s", key)
		seen[key] = true
		a.w.validateShape(key, m, k)
		fmt.Fprintf(idx, "// %s\n", key)
		for _, f := range a.frames[key] {
			t := f.a
			require(t.m*t.k <= 4096*1280 && (f.g == 0 || f.g == -1 || f.g >= 32), "oversized frame")
			fmt.Fprintf(idx, "Frame{pos:%d,size:%d,g:%d,row:%d,col:%d,m:%d,k:%d,decoded:%d},\n", f.pos, f.size, f.g, t.row, t.col, t.m, t.k, zeroDecodedCRC(a, f))
			frames++
		}
	}
	w := a.w
	d, kv := w.D, w.Head*w.KV
	add(emb, w.V, d)
	for l := range w.Layers {
		base := fmt.Sprintf("model.layers.%d.", l)
		add(base+"input_layernorm", 1, d)
		names := layerKeys(l)
		add(names[0], d, d)
		add(names[1], kv, d)
		add(names[2], kv, d)
		add(names[3], d, d)
		add(base+"post_attention_layernorm", 1, d)
		add(names[4], w.F, d)
		add(names[5], w.F, d)
		add(names[6], d, w.F)
	}
	add("model.norm", 1, d)
	add(head, w.V, d)
	fmt.Fprintln(idx, "];")
	require(frames == 339 && len(seen) == len(a.frames), "unexpected tile layout")
}

func zeroPack(args []string) {
	require(len(args) == 1, "zero-pack address")
	addr, err := strconv.ParseUint(args[0], 0, 32)
	check(err)
	zeroHash(zeroModel, zeroSHA)
	zeroHash(root+"/tokenizer.model", "008293028e1a9d9a1038d9b63d989a2319797dfeaa03f171093a57b33a3a8277")
	zeroHash(root+"/config.json", "09d5e9f815960ebfd59aa88df9de583ea1899c50662905b1b83ef68dcb9639c9")
	a := loadArchive(zeroModel, root, 0)
	defer a.close()
	require(addr >= 80<<20 && addr+uint64(a.bytes) <= 384<<20, "model outside RAM map")
	check(os.MkdirAll(zeroAssets, 0755))
	check(os.MkdirAll(zeroBoot, 0755))
	f, err := os.Create(zeroBoot + "/model.sfm.part")
	check(err)
	h := crc32.NewIEEE()
	n, err := io.Copy(io.MultiWriter(f, h), io.NewSectionReader(a.w.file, 0, a.bytes))
	check(err)
	require(n == a.bytes, "short copy")
	check(f.Close())
	zeroHash(zeroBoot+"/model.sfm.part", zeroSHA)
	check(os.Rename(zeroBoot+"/model.sfm.part", zeroBoot+"/model.sfm"))
	var idx bytes.Buffer
	fmt.Fprintf(&idx, "const MODEL_LEN:usize=%d;\nconst MODEL_CRC:u32=%d;\n", n, h.Sum32())
	fmt.Fprintf(&idx, "const CTX:usize=%d;\nconst BATCH:usize=%d;\n", zeroContext, zeroBatch)
	zeroTokenizer(&idx, newTextModel())
	zeroRope(a.w)
	zeroIndex(&idx, a)
	zeroAsset("model.addr", []byte(args[0]))
	zeroAsset("index.rs", idx.Bytes())
	fmt.Printf("SFM2 sha256=%s crc32=%08x bytes=%d range=[0x%x,0x%x) frames=339\n", zeroSHA, h.Sum32(), n, addr, addr+uint64(n))
}

func init() { actions["zero-pack"] = zeroPack }
