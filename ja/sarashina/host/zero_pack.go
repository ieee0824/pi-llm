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

func zeroDigest(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func zeroHash(file, expected string) {
	digest, err := zeroDigest(file)
	check(err)
	require(digest == expected, "wrong sha256: %s", file)
}

func zeroAsset(dir, name string, buf []byte) {
	file := filepath.Join(dir, name)
	check(os.WriteFile(file+".part", buf, 0644))
	check(os.Rename(file+".part", file))
}

// Headerless little-endian tables. The original ID order and scores are
// retained. Only normal unigram pieces participate in the string lookup.
func zeroTokenizer(dir string, idx *bytes.Buffer, v textModel) {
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
	zeroAsset(dir, "names.bin", names)
	zeroAsset(dir, "offsets.bin", offsets)
	zeroAsset(dir, "scores.bin", scores)
	zeroAsset(dir, "hashes.bin", hashes)
	fmt.Fprintf(idx, "const MAX_PIECE:usize=%d;\nconst UNK:f32=f32::from_bits(%d);\n", v.longest, math.Float32bits(v.unk))
}

func zeroRopeTable(dir string, w *weights, positions int) {
	var raw []byte
	for pos := range positions {
		for j := range w.Head / 2 {
			sn, cs := math.Sincos(float64(pos) * math.Pow(w.Theta, -float64(j)/float64(w.Head/2)))
			raw = le.AppendUint32(raw, math.Float32bits(float32(sn)))
			raw = le.AppendUint32(raw, math.Float32bits(float32(cs)))
		}
	}
	zeroAsset(dir, "rope.bin", raw)
}

// A second checksum covers the *decoded* byte streams of each tile, so
// the guest's optional audit also checks tiles never used for embedding.
func zeroDecodedCRC(a *archive, f pieceAt, layouts []*packDigest, linear bool) uint32 {
	b := a.read(f)
	if !linear || f.g == 0 {
		for _, d := range layouts {
			d.skip(b)
		}
	}
	if f.g == 0 {
		return crc32.ChecksumIEEE(b)
	}
	g := f.g
	if g < 0 {
		g = f.a.k
	}
	q := unentropy(b, f.a.m, f.a.k, g)
	if linear {
		for _, d := range layouts {
			d.frame(f, q)
		}
	}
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

// The ARM layout uses inference order, not the order of the SFM2 file.
func visitZeroTensors(a *archive, add func(string, int, int)) {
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
}

func zeroIndex(idx *bytes.Buffer, a *archive, dev bool) {
	var mids, seek bytes.Buffer
	var layouts []*packDigest
	if dev {
		layouts = []*packDigest{newPackDigest(int(a.bytes)), newPackDigest(int(a.bytes))}
		layouts[1].direct = true
		for _, bits := range []int{4, 2} {
			d := newPackDigest(int(a.bytes))
			d.direct, d.minBits = true, bits
			layouts = append(layouts, d)
		}
		fmt.Fprintln(&mids, `#[cfg(feature = "dual-rans")]`)
		fmt.Fprintln(&mids, "static RANS_MIDS:[(u32,u32);339]=[")
		fmt.Fprintln(&seek, `#[cfg(feature = "row-index")]`)
		fmt.Fprintf(&seek, "static EMB_SEEK:sfm::DevTable<[[(u32,[(u32,u32);%d]);3];EMB_FRAMES]>=sfm::DevTable::new(*b\"PiDevIndex7\\0\",[\n", 4096/devEmbedStep)
	}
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
			fmt.Fprintf(idx, "Frame{pos:%d,size:%d,g:%d,row:%d,col:%d,m:%d,k:%d,decoded:%d},\n", f.pos, f.size, f.g, t.row, t.col, t.m, t.k, zeroDecodedCRC(a, f, layouts, key != emb))
			if dev {
				var pos, x uint32
				if f.g != 0 {
					data := a.read(f)
					pos, x = devMidpoint(data, t.m*t.k)
					if key == emb {
						require(t.row == frames*4096, "embedding order")
						devEmbedIndex(&seek, data, f)
					}
				}
				fmt.Fprintf(&mids, "(%d,%d),\n", pos, x)
			}
			frames++
		}
	}
	visitZeroTensors(a, add)
	fmt.Fprintln(idx, "];")
	if dev {
		fmt.Fprintln(&mids, "];")
		idx.Write(mids.Bytes())
		fmt.Fprintln(&seek, "]);")
		idx.Write(seek.Bytes())
		layouts[0].finish(idx)
		layouts[1].finish(idx)
		// Use a fixed 4-bit offset for the high plane where it fits.
		// Only try 2 bits for an archive that does not otherwise fit.
		chosen := layouts[2]
		if !chosen.fits() {
			chosen = layouts[3]
		}
		chosen.finish(idx)
	}
	require(frames == 339 && len(seen) == len(a.frames), "unexpected tile layout")
}

func zeroPack(args []string) {
	require(len(args) == 1, "zero-pack address")
	zeroHash(zeroModel, zeroSHA)
	packZeroImage(zeroDir, args[0], zeroModel, zeroSHA, zeroContext)
}

// Rebuild the index for the exact incoming archive, keeping the published
// 290 MB firmware and its fixed SHA-256 check in a separate directory.
func devPack(args []string) {
	dir, positions := "build/sarashina/dev", zeroContext
	if len(args) > 0 && args[0] == "--kv2048" {
		dir, positions, args = dir+"-kv2048", 2048, args[1:]
	}
	require(len(args) == 1, "dev-pack [--kv2048] MODEL.SFM")
	exe, err := os.Executable()
	check(err)
	packer, err := zeroDigest(exe)
	check(err)
	input, err := zeroDigest(args[0])
	check(err)
	checkZeroInputs()
	if old, err := os.ReadFile(dir + "/assets/dev.sha256"); err == nil {
		if expected, err := devManifest(dir, packer, input); err == nil && bytes.Equal(old, expected) {
			fmt.Printf("SFM2 verified cached index sha256=%s frames=339\n", input)
			return
		}
	}
	packZeroImage(dir, "0x05000000", args[0], "", positions)
	manifest, err := devManifest(dir, packer, input)
	check(err)
	zeroAsset(dir+"/assets", "dev.sha256", manifest)
}

// Only skip decoding all 339 tiles if the actual source, staged copy,
// generated tables, index and the program that produced them match.
// This marker is written last and contains no absolute machine paths.
func devManifest(dir, packer, input string) ([]byte, error) {
	output, err := zeroDigest(filepath.Join(dir, "boot", "model.sfm"))
	if err != nil {
		return nil, err
	}
	if output != input {
		return nil, fmt.Errorf("staged model differs from input")
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s  mix\n%s  model.sfm\n", packer, input)
	for _, name := range []string{"model.addr", "names.bin", "offsets.bin", "scores.bin", "hashes.bin", "rope.bin", "index.rs"} {
		digest, err := zeroDigest(filepath.Join(dir, "assets", name))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "%s  %s\n", digest, name)
	}
	return b.Bytes(), nil
}

func packZeroImage(output, address, model, expected string, positions int) {
	addr, err := strconv.ParseUint(address, 0, 32)
	check(err)
	checkZeroInputs()
	a := loadArchive(model, root, 0)
	defer a.close()
	limit := uint64(384 << 20)
	if expected == "" {
		limit -= 8 << 20
	}
	require(addr >= 80<<20 && addr+uint64(a.bytes) <= limit, "model outside RAM map")
	dir, boot := filepath.Join(output, "assets"), filepath.Join(output, "boot")
	check(os.MkdirAll(dir, 0755))
	check(os.MkdirAll(boot, 0755))
	dst := filepath.Join(boot, "model.sfm")
	f, err := os.CreateTemp(boot, ".model-*")
	check(err)
	defer func() { f.Close(); os.Remove(f.Name()) }()
	h, sum := crc32.NewIEEE(), sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, sum), io.NewSectionReader(a.w.file, 0, a.bytes))
	check(err)
	require(n == a.bytes, "short copy")
	check(f.Close())
	actual := fmt.Sprintf("%x", sum.Sum(nil))
	require(expected == "" || expected == actual, "original model changed")
	zeroHash(f.Name(), actual)
	var idx bytes.Buffer
	fmt.Fprintf(&idx, "const MODEL_LEN:usize=%d;\nconst MODEL_CRC:u32=%d;\n", n, h.Sum32())
	fmt.Fprintf(&idx, "const CTX:usize=%d;\nconst BATCH:usize=%d;\n", positions, zeroBatch)
	zeroTokenizer(dir, &idx, newTextModel())
	zeroRopeTable(dir, a.w, positions)
	zeroIndex(&idx, a, expected == "")
	zeroHash(model, actual)
	check(os.Rename(f.Name(), dst))
	zeroAsset(dir, "model.addr", []byte(address))
	zeroAsset(dir, "index.rs", idx.Bytes())
	fmt.Printf("SFM2 sha256=%s crc32=%08x bytes=%d range=[0x%x,0x%x) frames=339\n", actual, h.Sum32(), n, addr, addr+uint64(n))
}

// Use the selected model for an independent Mac token reference.
func devReference(args []string) {
	require(len(args) >= 3, "dev-reference MODEL.SFM LIMIT PROMPT...")
	n := iOf(args[1])
	require(n > 0 && n < zeroContext, "invalid length")
	a := loadArchive(args[0], root, 0)
	defer a.close()
	tok := newTextModel()
	w, _ := resident(a.w)
	for _, prompt := range args[2:] {
		zeroRef(w, tok, prompt, n)
	}
}

func init() {
	actions["zero-pack"] = zeroPack
	actions["dev-pack"] = devPack
	actions["dev-reference"] = devReference
}

func checkZeroInputs() {
	zeroHash(root+"/tokenizer.model", "008293028e1a9d9a1038d9b63d989a2319797dfeaa03f171093a57b33a3a8277")
	zeroHash(root+"/config.json", "09d5e9f815960ebfd59aa88df9de583ea1899c50662905b1b83ef68dcb9639c9")
}
