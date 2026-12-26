//go:build qwf

package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// QRS1 inherits QFC1's fixed tensor order, directory lengths, exact vector
// encoding and scale/reference bytes. One selector per coefficient page
// identifies the base/residual codec. QFC1 tags are disjoint (under 32).
const oldFile = residualDir + "/literal-compact.qfc"
const oldSHA = "ce519a1423b32c46daf2dfc4f3cee2066562e7101d0e2dfc9ae2c7b63fe4d2a0"
const firstSplit = 32

// Pairs have stable on-disk IDs. Registration order never changes them.
var profiles = []string{"flat2", "flat3", "match2", "match3", "wrap2", "wrap3", "clip2", "clip3", "peak2", "peak3", "flag2", "flag3", "direct2", "direct3", "ends2", "ends3", "tune2", "tune3"}

type page struct {
	t         q.Tensor
	row, m, k int
	sc        []byte
	refs      []uint32
}

func (p page) hold() bool { return held(p.t, p.row) }

type encFunc func(page, []int8, int) ([]byte, parts)
type decFunc func(page, []byte, int) []int8

var encoders = map[string]encFunc{}
var decoders = map[string]decFunc{}

func init() {
	for _, codec := range []string{"flat", "match"} {
		encoders[codec] = func(_ page, a []int8, b int) ([]byte, parts) { return fixedPack(a, b, codec == "match") }
		decoders[codec] = func(p page, x []byte, b int) []int8 { return fixedUnpack(x, p.m*p.k, b, codec == "match") }
	}
	commands["pack"] = packSplit
	commands["restore"] = restoreSplit
	commands["verify"] = restoreSplit
	commands["verify-old"] = func(_ []string) {
		if _, err := os.Stat(oldFile); os.IsNotExist(err) {
			// Build the fixed side streams directly from QW41. This does
			// not require or modify any earlier experiment's artifacts.
			compressFile(original(), "literal-compact", literal4, true)
		}
		b, hash := decompressFile(oldFile)
		must(hash == oldSHA && bytes.Equal(b, original()), "QFC1 mismatch")
		fmt.Printf("QFC1 %s -> QW41 %x (%d bytes, exact)\n", hash, sha256.Sum256(b), len(b))
	}
}

func register(name string, enc encFunc, dec decFunc) {
	must(encoders[name] == nil && name != "", "duplicate codec")
	encoders[name] = enc
	decoders[name] = dec
	must(slices.Contains(profiles, name+"2") && slices.Contains(profiles, name+"3"), "unassigned profile")
}
func profile(id byte) (string, int) {
	if id == controlTag {
		return "ends", 4
	}
	ix := int(id) - firstSplit
	must(ix >= 0 && ix < len(profiles), "invalid profile")
	name := profiles[ix]
	return name[:len(name)-1], ix%2 + 2
}

type fileReader struct{ data []byte }

func (r *fileReader) get(n int) []byte { return takeData(&r.data, n) }
func (r *fileReader) chunk() ([]byte, []byte) {
	lens := r.get(8)
	return r.get(int(q.LE.Uint32(lens))), r.get(int(q.LE.Uint32(lens[4:])))
}
func openData(f string, ref bool) *fileReader {
	data, err := os.ReadFile(f)
	check(err)
	must(len(data) > 104+32, "missing footer")
	body := data[:len(data)-32]
	sum := sha256.Sum256(body)
	must(bytes.Equal(data[len(body):], sum[:]), "archive checksum mismatch")
	if ref {
		must(fmt.Sprintf("%x", sha256.Sum256(data)) == oldSHA, "expected QFC1 literal-compact")
	}
	r := &fileReader{data: body}
	head := r.get(8)
	if ref {
		must(string(head[:4]) == "QFC1" && head[4] == literal4 && head[5] == 2, "reference layout")
	} else {
		must(string(head[:4]) == "QRS1" && head[4] == 1 && head[5] == 0, "format or version")
	}
	must(q.LE.Uint16(head[6:]) == rowsPerBlock, "unexpected page size")
	must(fmt.Sprintf("%x", r.get(32)) == baseSHA, "wrong QW41 digest")
	must(bytes.Equal(r.get(q.Header), q.ArchiveHeader()), "incorrect model shape")
	return r
}

// Reuse QFC1's optional literal references. Scale bytes are copied directly
// from an earlier row only when the multiplier itself was also identical.
func readScales(model []byte, pg page, data []byte) []uint32 {
	if data[0] != 3 {
		undoAutoScales(pg.sc, data, pg.k)
		return nil
	}
	must(pg.t.Key == q.Emb, "references outside embedding")
	width := pg.k / q.G
	data = data[1:]
	refs := decodeRefs(&data, pg.row, pg.m, width)
	opt := data[0]
	data = data[1:]
	short := opt == 3
	if short {
		opt = 1
	}
	must(opt <= 2, "invalid reference scales")
	skip, n := copiedScales(refs, width, opt)
	thin := make([]byte, n*4)
	if opt == 1 {
		if short {
			data = append(make([]byte, n*2), data...)
		}
		unpackScales(thin, data)
	} else {
		undoAutoScales(thin, data, pg.k)
	}
	for g, id := range refs {
		offset := pg.t.Scales + 4*(pg.row*width+g)
		if !skip[g] {
			copy(model[offset:][:4], takeData(&thin, 4))
			continue
		}
		from := (int(id&^sameScale)-1)*width + g%width
		prior := pg.t.Scales + 4*from
		must(prior < offset && prior >= pg.t.Scales, "invalid reference")
		copy(model[offset:][:4], model[prior:][:4])
	}
	must(len(thin) == 0, "unused scales")
	return refs
}
func fillRefs(model []byte, pg page, a []int8) {
	for g, id := range pg.refs {
		if id == 0 {
			continue
		}
		row, col := int(id&^sameScale)-1, g%(pg.k/q.G)*q.G
		dst := a[g*q.G:][:q.G]
		if row >= pg.row {
			copy(dst, a[(row-pg.row)*pg.k+col:][:q.G])
			continue
		}
		i := pg.t.Off + row/16*8*pg.k + col*8 + row%16*4
		for j := range dst {
			x := model[i+(j/8)*64+j%4]
			dst[j] = int8((x>>(4*((j/4)&1)))&15) - 8
		}
	}
}
func restoreData(file string) []byte {
	r := openData(file, false)
	b := make([]byte, q.Size)
	copy(b, q.ArchiveHeader())
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			decodeVector(b[t.Off:][:4*t.Rows], r.get(2*t.Rows))
			continue
		}
		blocks(b, t, func(row, m, k int, raw, sc []byte) {
			mult, values := r.chunk()
			pg := page{t, row, m, k, sc, nil}
			if values[0] < firstSplit {
				// An unmodified, explicitly tagged QFC1 page in a hybrid file.
				var a []int8
				if t.Key == q.Emb && mult[0] == 3 {
					a = unpackLiteral(b, t, row, m, k, sc, mult[1:], values)
				} else {
					undoAutoScales(sc, mult, k)
					a = unpackDigits(smart, values, m, k, sc)
				}
				storeCodes(raw, a, m, k)
				return
			}
			pg.refs = readScales(b, pg, mult)
			name, width := profile(values[0])
			a := decoders[name](pg, values[1:], width)
			if name != "match" && name != "flat" && name != "flag" && name != "direct" {
				fillRefs(b, pg, a)
			}
			storeCodes(raw, a, m, k)
		})
	}
	must(len(r.data) == 0, "trailing pages")
	must(fmt.Sprintf("%x", sha256.Sum256(b)) == baseSHA, "decoded model checksum mismatch")
	return b
}
func restoreSplit(args []string) {
	write := os.Args[1] == "restore"
	must((write && len(args) == 2) || (!write && len(args) == 1), "verify FILE or restore FILE OUTPUT")
	b := restoreData(args[0])
	if write {
		w, e := os.OpenFile(args[1], os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		check(e)
		_, e = w.Write(b)
		check(e)
		check(w.Close())
	}
	fmt.Printf("%s -> %x %d B\n", args[0], sha256.Sum256(b), len(b))
}

type writer struct {
	label                                                          string
	fp                                                             *os.File
	buf                                                            *bufio.Writer
	log                                                            *os.File
	dig                                                            hash.Hash
	total, base, pos, corr, tags, scales, vectors, matched, spills int
}

func startWriter(label string, model []byte) *writer {
	file, err := os.Create(path(label + ".qrs.part"))
	check(err)
	log, err := os.Create(path(label + ".csv.part"))
	check(err)
	h := sha256.New()
	w := &writer{label: label, fp: file, log: log, dig: h, buf: bufio.NewWriterSize(io.MultiWriter(file, h), 1<<20)}
	fmt.Fprintln(log, "matrix,layer,role,row,rows,columns,holdout,method,coefficients,base_B,position_B,correction_B,tag_B,scale_refs_B,matched_tiles,spills,code_B,qfc_code_B")
	head := q.LE.AppendUint16([]byte{'Q', 'R', 'S', '1', 1, 0}, rowsPerBlock)
	sum := sha256.Sum256(model)
	w.add(head)
	w.add(sum[:])
	w.add(model[:q.Header])
	return w
}
func (w *writer) add(p []byte) {
	n, e := w.buf.Write(p)
	check(e)
	w.total += n
}
func (w *writer) putPage(pg page, mult, v []byte, c parts, oldLen int) {
	must(len(v) == c.bytes()+1, "accounting")
	sizes := q.LE.AppendUint32(nil, uint32(len(mult)))
	w.add(q.LE.AppendUint32(sizes, uint32(len(v))))
	w.add(mult)
	w.add(v)
	w.base += c.Base
	w.pos += c.Position
	w.corr += c.Corrections
	w.matched += c.Matched
	w.spills += c.Spills
	w.scales += len(mult)
	w.tags++
	mode := "QFC1"
	if v[0] == controlTag {
		mode = "ends4"
	} else if v[0] >= firstSplit {
		mode = profiles[v[0]-firstSplit]
	}
	_, e := fmt.Fprintf(w.log, "%s,%d,%s,%d,%d,%d,%t,%s,%d,%d,%d,%d,1,%d,%d,%d,%d,%d\n", pg.t.Key, layer(pg.t), role(pg.t), pg.row, pg.m, pg.k, pg.hold(), mode, pg.m*pg.k, c.Base, c.Position, c.Corrections, len(mult), c.Matched, c.Spills, len(v), oldLen)
	check(e)
}
func (w *writer) closeAndCheck(model []byte) {
	check(w.buf.Flush())
	_, err := w.fp.Write(w.dig.Sum(nil))
	check(err)
	w.total += 32
	check(w.fp.Close())
	check(w.log.Close())
	target := path(w.label + ".qrs")
	s, e := os.Stat(target + ".part")
	check(e)
	must(s.Size() == int64(w.total), "file size")
	overhead := w.total - w.base - w.pos - w.corr - w.tags - w.scales - w.vectors
	must(w.tags == 339 && overhead == 2848, "page count or accounting mismatch")
	must(bytes.Equal(restoreData(target+".part"), model), "round trip")
	check(os.Rename(target+".part", target))
	check(os.Rename(path(w.label+".csv.part"), path(w.label+".csv")))
	fmt.Printf("%-12s %d B (%+.5f%% saved) base=%d position=%d corrections=%d tags=%d scale+refs=%d vec=%d overhead=%d matched=%d spills=%d exact\n", w.label, w.total, pct(q.Size-w.total, q.Size), w.base, w.pos, w.corr, w.tags, w.scales, w.vectors, overhead, w.matched, w.spills)
}

func packSplit(args []string) {
	must(len(args) > 0, "pack needs profiles")
	ids := make([]int, len(args))
	for j, name := range args {
		ids[j] = slices.Index(profiles, name)
		must(ids[j] >= 0 && slices.Index(args, name) == j, "bad/duplicate mode "+name)
	}
	model := original()
	old := openData(oldFile, true)
	out := make([]*writer, len(ids))
	for j, name := range args {
		out[j] = startWriter(name, model)
	}
	start := time.Now()
	n := 0
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			v := old.get(t.Rows * 2)
			for _, w := range out {
				w.add(v)
				w.vectors += len(v)
			}
			continue
		}
		blocks(model, t, func(row, m, k int, raw, sc []byte) {
			mult, digits := old.chunk()
			pg := page{t, row, m, k, sc, nil}
			if t.Key == q.Emb && mult[0] == 3 {
				p := mult[1:]
				pg.refs = decodeRefs(&p, row, m, k/q.G)
			}
			a := codes(raw, m, k)
			for i, ix := range ids {
				id := byte(firstSplit + ix)
				name, bits := profile(id)
				stream, c := encoders[name](pg, a, bits)
				val := make([]byte, 1, len(stream)+1)
				val[0] = id
				out[i].putPage(pg, mult, append(val, stream...), c, len(digits))
			}
			n++
			if n%75 == 0 {
				fmt.Printf("encoded %d/339 pages in %v\n", n, time.Since(start).Round(time.Second))
			}
		})
	}
	must(len(old.data) == 0, "unused reference")
	for _, w := range out {
		w.closeAndCheck(model)
	}
}
