//go:build ignore

package qpu

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"
)

var issueCount int
var attentionReads []uint32
var fourRequests bool
var peakSecond int

func TestStable(t *testing.T) {
	const U, Q, K, V, Y uint32 = 0x41000000, 0x42000000, 0x43000000, 0x44000000, 0x45000000
	progs := [][]instruction{
		program(t, "qwenattntrio"), program(t, "qwenattnstable3"), program(t, "qwenattnstable"),
		program(t, "qwenattnrotate"), program(t, "qwenattnsteady"),
		program(t, "qwenattncover"), program(t, "qwenattncover3"), program(t, "qwenattnflowkv"),
		program(t, "qwenattnkvpair"), program(t, "qwenattnkvburst"),
	}
	type tally struct {
		words, requests int
		cost            [10]int
	}
	fmt.Println("rtz heads distribution outputs reads old triple both rotate steady cover cover3 flowkv kvpair kvburst")
	for heads := 1; heads <= 3; heads++ {
		for _, kind := range []string{"equal", "increasing", "decreasing", "different", "mixed"} {
			var ct tally
			ns := []int{1, 2, 3, 4, 7, 32, 65, 128, 257}
			if kind == "mixed" {
				ns = append(ns, 513, 2047, 4095, 4096)
			}
			for _, n := range ns {
				mem := map[uint32]uint32{}
				wire := []uint32{1, uint32(n), Q, K, V, Y}
				switch heads {
				case 1:
					wire = []uint32{0, 0, 1, uint32(n), Q, K, V, Y}
				case 2:
					wire = []uint32{0, 1, uint32(n), Q, K, V, Y, 0}
				}
				for i, v := range wire {
					mem[U+uint32(i*4)] = v
				}
				for h := 0; h < heads; h++ {
					for i := 0; i < 64; i++ {
						f := float32(1+h) / 16
						if kind == "different" && h == heads-1 {
							f = -f
						}
						if kind == "mixed" {
							f = float32(((i+64*h)*59+5)%89-44) / 16
						}
						mem[Q+uint32((h*64+i)*4)] = math.Float32bits(f)
					}
				}
				for i := 0; i < n*64; i++ {
					f := float32(i/64) / 128
					switch kind {
					case "equal":
						f = 0
					case "decreasing", "different":
						f = -f
					case "mixed":
						f = float32((i*319+i/11+23)%151-75) / 8
					}
					v := float32((i*113+i/31+47)%97-48) / 16
					addr, sh := uint32(4*(i/2)), 16*(i%2)
					mem[K+addr] |= (math.Float32bits(f) >> 16) << sh
					mem[V+addr] |= (math.Float32bits(v) >> 16) << sh
				}
				var want map[uint32]uint32
				var req []uint32
				for i, prog := range progs {
					issueCount = 0
					peakSecond = 0
					fourRequests = i >= 5
					got := runAttention(prog, mem, U)
					expected := 0
					if i >= 8 && heads > 1 {
						expected = 2
						if i == 9 && n > 1 {
							expected = 4
						}
					}
					if peakSecond != expected {
						t.Fatalf("heads=%d n=%d program=%d TMU1 %d expected %d", heads, n, i, peakSecond, expected)
					}
					ct.cost[i] += issueCount
					if len(got) != heads*64 || len(attentionReads) != (4*heads+4*n)*16 {
						t.Fatalf("heads=%d n=%d i=%d len=%d reads=%d", heads, n, i, len(got), len(attentionReads))
					}
					if i == 0 {
						want = got
						req = attentionReads
						ct.words += len(got)
						ct.requests += len(req)
					} else if !maps.Equal(got, want) || !slices.Equal(attentionReads, req) {
						t.Fatalf("heads=%d mode=%s n=%d version=%d", heads, kind, n, i)
					}
				}
				if heads == 2 {
					// H13 reroutes whole heads only. Compare each plain DMA,
					// including the second query's independent Q and Y bases.
					src := map[uint32]uint32{}
					fourRequests = false
					for h := uint32(0); h < 2; h++ {
						one := []uint32{0, 0, 1, uint32(n), Q + 256*h, K, V, Y + 256*h}
						for j, v := range one {
							mem[U+uint32(j*4)] = v
						}
						got := runAttention(progs[4], mem, U)
						if len(got) != 64 || len(attentionReads) != (4+4*n)*16 {
							t.Fatalf("head=%d n=%d mode=%s wrong DMA or K/V count", h, n, kind)
						}
						maps.Copy(src, got)
					}
					if !maps.Equal(want, src) {
						t.Fatalf("paired vs separate heads mode=%s n=%d", kind, n)
					}
				}
			}
			fmt.Println(rtz, heads, kind, ct.words, ct.requests, ct.cost[0], ct.cost[1], ct.cost[2], ct.cost[3], ct.cost[4], ct.cost[5], ct.cost[6], ct.cost[7], ct.cost[8], ct.cost[9])
			if ct.cost[8] != ct.cost[7] || ct.cost[9] != ct.cost[7] {
				t.Fatal("changing the queues changed the instruction count")
			}
			if ct.cost[5] != ct.cost[0] || ct.cost[6] != ct.cost[1] || ct.cost[7] != ct.cost[4] {
				t.Fatal("read scheduling changed the instruction count")
			}
			if heads > 1 && (ct.cost[3] >= ct.cost[0] || ct.cost[4] >= ct.cost[2]) {
				t.Fatal("pipelined rotate did not reduce issue count")
			}
			if heads > 1 && ct.cost[0] <= ct.cost[2] && kind == "decreasing" {
				t.Fatal("stable path not taken")
			}
		}
	}
}
