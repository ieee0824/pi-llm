// Count dynamic inner-loop branches for the record build from the actual
// bitstream. Not a measurement of ARM cycles, taken branches or mispredicts.
// See the accompanying disassembly excerpt. Run from the repository root.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"strings"
)

func load(path string) []byte {
	b, e := os.ReadFile(path)
	if e != nil {
		panic(e)
	}
	return b
}

type counts struct {
	tiles, macs, groups, bytesRaw, fast, tail int64
	renorm, slow                              [3]int64
}

func (c *counts) stream(src, dst []byte) []byte {
	le := binary.LittleEndian
	n := int(le.Uint16(src))
	src = src[2:]
	if n == 0 {
		c.bytesRaw += int64(len(dst))
		copy(dst, src[:len(dst)])
		return src[len(dst):]
	}
	var table [4096]uint32
	slot := 0
	for range n {
		freq := int(le.Uint16(src[1:]))
		if freq < 1 {
			panic("frequency")
		}
		for j := 0; j < freq; j++ {
			table[slot] = uint32(src[0]) | uint32(j)<<8 | uint32(freq-1)<<20
			slot++
		}
		src = src[3:]
	}
	if slot != len(table) {
		panic("probability table")
	}
	x := le.Uint32(src)
	src = src[4:]
	for len(dst) > 0 {
		// Same per-strip safety bound as sfm::stream. The two scale
		// streams follow the codes, so reserved bytes can include them.
		size := min(8192, len(dst))
		wide := min(size, len(src)/2) &^ 3
		c.fast += int64(wide)
		c.tail += int64(size - wide)
		for i := range size {
			u := table[x&4095]
			dst[i] = byte(u)
			x = (1+(u>>20))*(x>>12) + ((u >> 8) & 4095)
			r := 0
			for x < 1<<23 {
				x = (x << 8) | uint32(src[0])
				src = src[1:]
				r++
			}
			c.renorm[r]++
			if i >= wide {
				c.slow[r]++
			}
		}
		dst = dst[size:]
	}
	if x != 1<<23 {
		panic("rANS final state")
	}
	return src
}
func main() {
	file := load("build/sarashina/qpu-sd/boot/model.sfm")
	if fmt.Sprintf("%x", sha256.Sum256(file)) != "a90703bfdb67aa5abd88c9e0cab3beb405bcbc897110a9ba4580aa2d4fdc9306" {
		panic("wrong SFM2")
	}
	var c counts
	var probe lineProbe
	tmp := make([]byte, 6<<20)
	idx := 0
	for _, line := range strings.Split(string(load("build/sarashina/zero/assets/index.rs")), "\n") {
		if !strings.HasPrefix(line, "Frame{") {
			continue
		}
		var pos, size, g, row, col, m, k int
		var crc uint32
		n, e := fmt.Sscanf(line, "Frame{pos:%d,size:%d,g:%d,row:%d,col:%d,m:%d,k:%d,decoded:%d},", &pos, &size, &g, &row, &col, &m, &k, &crc)
		if e != nil || n != 8 {
			panic("bad index")
		}
		idx++
		if idx <= 25 || g == 0 {
			continue
		} // one variable embedding lookup and RMS norms excluded
		if g == -1 {
			g = k
		}
		if g%8 != 0 || k%8 != 0 {
			panic("scalar tail in dot")
		}
		c.tiles++
		c.macs += int64(m * k)
		groups := m * ((k + g - 1) / g)
		c.groups += int64(groups)
		src := file[pos : pos+size]
		offset := 0
		for _, length := range []int{m * k, groups, groups} {
			src = c.stream(src, tmp[offset:offset+length])
			offset += length
		}
		if len(src) != 0 || crc32.ChecksumIEEE(tmp[:offset]) != crc {
			panic("CRC mismatch")
		}
		probe.capture(idx-1, tmp[:offset], m, k, groups)
	}
	if idx != 339 || c.tiles != 265 || c.renorm[0]+c.renorm[1]+c.renorm[2] != c.fast+c.tail ||
		c.fast+c.tail+c.bytesRaw != c.macs+2*c.groups {
		panic("unexpected totals")
	}
	// 0x117ec and 0x11810 per scalar symbol, plus the input bound and
	// next-byte decision per consumed byte (0x11818, 0x11834, 0x11840).
	base := 2 * (c.fast + c.tail + c.renorm[1] + 2*c.renorm[2])
	fast := c.fast/4 + 2*(c.tail+c.slow[1]+2*c.slow[2])
	fmt.Printf("projection_tiles=%d crc_matches=%d elements=%d group_dots=%d\n", c.tiles, c.tiles, c.macs, c.groups)
	fmt.Printf("raw_bytes=%d rans_symbols=%d unrolled=%d scalar_tail=%d\n", c.bytesRaw, c.fast+c.tail, c.fast, c.tail)
	fmt.Printf("renorm_0_1_2=%v scalar_tail_0_1_2=%v\n", c.renorm, c.slow)
	fmt.Printf("decode_inner_conditional_branches=%d optimized=%d ratio=%.4f\n", base, fast, float64(base)/float64(fast))
	fmt.Printf("dot_inner_conditional_branches=%d unrolled=%d ratio=8\n", c.macs, c.macs/8)
	probe.report()
}
