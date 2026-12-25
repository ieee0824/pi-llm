//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"os"
)

// Emit the already-striped QW41 layout of a standalone matrix.
// Quantized values replace the input so we can score the exported model.
func wireMatrix(w []float32, k int) []byte {
	m := len(w) / k
	if m%128 != 0 || k%32 != 0 || m*k != len(w) {
		panic("wire shape")
	}
	buf := make([]byte, m*k*5/8)
	for r := range m {
		for g := range k / 32 {
			base := (r/64*(k/32)+g)*1280 + r%64*4
			row := w[r*k+g*32:][:32]
			var peak float32
			for _, v := range row {
				if math.Abs(float64(v)) > math.Abs(float64(peak)) {
					peak = v
				}
			}
			scale := peak / (-8)
			binary.LittleEndian.PutUint32(buf[base+1024:], math.Float32bits(scale))
			for j, v := range row {
				code := 0
				if scale != 0 {
					code = min(7, max(-8, int(math.Round(float64(v/scale)))))
				}
				row[j] = scale * float32(code)
				buf[base+j/8*256+j%4] |= byte(code+8) << (j % 8 / 4 * 4)
			}
		}
	}
	return buf
}
func packDraft() {
	var net draftModel
	dst := "draft"
	if len(os.Args) > 2 {
		dst = os.Args[2]
	}
	load(dst, &net)
	hidD = len(net.W) / inD
	buf := wireMatrix(net.W, inD)
	buf = append(buf, wireMatrix(net.H, hidD)...)
	for _, id := range net.Out {
		buf = binary.LittleEndian.AppendUint32(buf, uint32(id))
	}
	check(os.WriteFile(work+"/"+dst+".bin", buf, 0644))
	fmt.Printf("draft bytes=%d sha=%x\n", len(buf), sha256.Sum256(buf))
	var data []sample
	var dev, extra draftData
	blob := read("build/qwen/boot/model.sfm")
	if crc32.ChecksumIEEE(blob) != 0xbe34a60c {
		panic("model")
	}
	loadDraftData(dst, "dev", &data)
	dev.add(blob, data[:6])
	data = nil
	loadDraftData(dst, shard(12), &data)
	extra.add(blob, data)
	net.test("teacher-validation", &extra, true)
	net.test("dev", &dev, true)
}
