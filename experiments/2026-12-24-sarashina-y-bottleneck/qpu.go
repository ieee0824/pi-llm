package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"strings"
)

// Parse the kernel's nested backwards branches, including all three delay
// slots in each loop. Each field is exclusive of the loops inside it.
type slots struct{ chunk, group, batch, bundle, once int }

func readSlots(name string, image []byte) slots {
	var code []byte
	var loops []int
	var sub, conv int
	scan("ja/sarashina/"+name+".inc", func(w []string) {
		var lo, hi uint32
		n, e := fmt.Sscanf(strings.Join(w, " "), "0x%x, 0x%x", &lo, &hi)
		require(e == nil && n == 2, "bad instruction")
		code = binary.LittleEndian.AppendUint32(code, lo)
		code = binary.LittleEndian.AppendUint32(code, hi)
		if hi>>28 == 15 {
			require(hi == 0xf03809e7 && int32(lo) < 0 && lo%8 == 0, "not relative anynz")
			length := int(-int32(lo)) / 8
			end := len(code)/8 + 3
			require(end >= length, "negative back edge")
			if len(loops) == 0 && name == "gemv4look" {
				// The subtract (byte unpack, immediate 8) and itof of each weight.
				for pc := end - length; pc < len(code)/8; pc++ {
					l, h := binary.LittleEndian.Uint32(code[8*pc:]), binary.LittleEndian.Uint32(code[8*pc+4:])
					if (l == 0x0d488dc0 || l == 0x0d4c8dc0) && h&0xf9ffffff == 0xd80208a7 {
						sub++
					}
					if l == 0x089e7480 && h == 0x100208a7 {
						conv++
					}
				}
			}
			loops = append(loops, length)
		}
	})
	require(bytes.Count(image, code) == 1, "%s kernel bytes not unique in boot image", name)
	require(len(loops) == 4, "unexpected program")
	if name == "gemv4look" {
		require(sub == 32 && conv == 32, "unexpected q4 conversion count %d/%d", sub, conv)
	}
	s := slots{loops[0], loops[1] - loops[0], loops[2] - loops[1], loops[3] - loops[2], len(code)/8 - loops[3]}
	fmt.Printf("%s words=%d exclusive=%+v\n", name, len(code)/8, s)
	return s
}

type frame struct {
	op      string
	m, k, g int
}

func index(path string) []frame {
	var frames []frame
	var name string
	scan(path, func(w []string) {
		if w[0] == "//" {
			name = w[1][strings.LastIndex(w[1], ".")+1:]
			return
		}
		if name == "embed_tokens" || !strings.HasPrefix(w[0], "Frame{") {
			return
		}
		var f frame
		var offset, size, row, col int
		got, err := fmt.Sscanf(w[0], "Frame{pos:%d,size:%d,g:%d,row:%d,col:%d,m:%d,k:%d,", &offset, &size, &f.g, &row, &col, &f.m, &f.k)
		require(got == 7 && err == nil, "bad index %s", w[0])
		if f.g == 0 {
			return
		}
		if f.g == -1 {
			f.g = f.k
		}
		require(f.k%32 == 0 && f.m%128 == 0 && f.g%32 == 0 && f.g > 0, "invalid dimensions")
		f.op = name
		frames = append(frames, f)
	})
	require(len(frames) == 265, "frame count")
	return frames
}

func ceil(x, y int) int { return (x + y - 1) / y }
func vectorWidth(n int) int {
	if n == 1 {
		return 1
	}
	if n >= 9 || (n+1)&2 == 0 {
		return 4
	}
	return 2
}

type cost struct{ frames, mac, scales, issued, longest, conversion int }

func (c *cost) add(f frame, n int, kernels map[int]slots) {
	w := vectorWidth(n)
	s := kernels[w]
	group := ceil(f.k, f.g)
	bundles := f.m / 16
	workers := 12
	if bundles < workers {
		workers = 8
	}
	rounds := ceil(n, w)
	perBundle := s.bundle + rounds*(s.batch+group*s.group+(f.k/32)*s.chunk)
	c.issued += workers*s.once + bundles*perBundle
	c.longest += s.once + ceil(bundles, workers)*perBundle
	if w == 1 {
		c.conversion += ceil(bundles, workers) * (f.k / 32) * 64
	}
	c.frames++
	c.mac += n * f.m * f.k
	c.scales += rounds * f.m * group
}

// The last output head consumes only the final hidden state. It is submitted
// just once even if prefill takes many batches.
func estimate(fs []frame, n int, kernels map[int]slots, op string) cost {
	var c cost
	for _, f := range fs {
		if op != "" && f.op != op {
			continue
		}
		if f.op == "lm_head" {
			c.add(f, 1, kernels)
			continue
		}
		for left := n; left > 0; left -= 16 {
			c.add(f, min(16, left), kernels)
		}
	}
	return c
}

// Rust panic locations move when lines are added under cfg. For a fresh
// build verify the ARM .text section, generated index, and each QPU program
// separately. Do not claim a different whole-image CRC is the board image.
func qpu(pi, dir string) {
	image, e := os.ReadFile(dir + "/boot/kernel.img")
	if e != nil {
		panic(e)
	}
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	require(len(image) == 4016984 && hash(image[:0x1d824]) == "481d1ca70680247662cf7fa52cdbb49409a7e607ee5cb1f5daa0e85f35655451", "ARM .text does not match the measured kernel")
	idx := dir + "/assets/index.rs"
	data, e := os.ReadFile(idx)
	if e != nil {
		panic(e)
	}
	require(hash(data) == "e6ce2e468ff16136511c6dba7d7845145206f34d0c44256d5b11f617a5ec5b8e", "wrong generated index")
	fmt.Printf("input_crc=%08x board_crc=c626818d ARM_text_and_index=matched\n", crc32.ChecksumIEEE(image))
	fs := index(idx)
	kernels := map[int]slots{1: readSlots("gemv4look", image), 2: readSlots("gemv4lookpair", image), 4: readSlots("gemv4quad", image)}
	q := readQueries(pi)
	require(len(q) == 5, "board log")
	// 16-lane QPU instruction issued in four system clocks. No stalls.
	ms := func(inst int) float64 { return float64(inst) * 4 / 300000 }
	fmt.Println("Decode: op frames MAC code_B scale_B aggregate_instructions longest_worker_instructions ideal_ms q4_sub_itof_ms")
	for _, op := range strings.Fields("q_proj k_proj v_proj o_proj gate_proj up_proj down_proj lm_head all") {
		c := estimate(fs, 1, kernels, strings.TrimSuffix(op, "all"))
		fmt.Printf("%s %d %d %d %d %d %d %.4f %.4f\n", op, c.frames, c.mac, c.mac/2, 4*c.scales, c.issued, c.longest, ms(c.longest), ms(c.conversion))
	}
	fmt.Println("Per prediction, GPU launch-to-completion intervals. 300 MHz assumed constant.")
	fmt.Println("new_positions frames ideal_ms gpu_lo_ms gpu_hi_ms ideal_div_hi_pct ideal_div_lo_pct")
	for _, item := range []struct {
		n int
		p record
	}{{1, avg(q[0].rows[1:])}, {1, avg(q[3].rows[1:6])}, {7, q[0].rows[0]}, {6, q[3].rows[0]}, {2047, q[1].rows[0]}} {
		c := estimate(fs, item.n, kernels, "")
		p := item.p
		require(p["calls"] == float64(c.frames) && p["v3d"] == 300e6, "clock or calls")
		lo, hi := p["gpu_lo"]/1000, p["gpu_hi"]/1000
		t := ms(c.longest)
		fmt.Printf("%d %d %.4f %.4f %.4f %.3f %.3f\n", item.n, c.frames, t, lo, hi, 100*t/hi, 100*t/lo)
	}
	fmt.Println("ARM per 1-token decode: end packed_KV_bytes_read restored_scalars score_pairs QK_MAC PV_MAC")
	for _, end := range []int{10, 128, 512, 2044, 2047} {
		rows := end * 24 * 8
		fmt.Printf("%d %d %d %d %d %d\n", end, rows*(84+74), rows*160, rows*2, rows*160, rows*160)
	}
}
