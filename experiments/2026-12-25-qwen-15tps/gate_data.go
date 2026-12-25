//go:build qwact

package main

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Export a small selection of real FFN inputs for the standalone ARM test.
// No weights, hidden-state file, or evaluation prompts are included in git.
func exportGate(m q.Model) {
	const count = 5 * q.L * 6
	rows := make([]byte, 0, 8+count*q.F*8)
	var checksum uint32
	var cases int
	for _, f := range []string{"trio-pair.log", "trio-prior.log"} {
		for _, t := range traces(base + f) {
			cases++
			r := reference{m: m}
			linear := reference{m: m}
			n := len(t.output) - 1
			if n < 6 {
				panic("short trace")
			}
			ids := slices.Concat(t.input, t.output[:n])
			layer := 0
			var gate []float32
			r.observe = func(key string, x []float32, k int) {
				g := strings.HasSuffix(key, "mlp.gate_proj.weight")
				if !g && !strings.HasSuffix(key, "mlp.up_proj.weight") {
					return
				}
				if g != (gate == nil) || k != q.D || len(x) != k*len(ids) {
					panic("FFN order")
				}
				out := linear.linear(key, x, k)
				if len(out) != q.F*len(ids) {
					panic("FFN shape")
				}
				if g {
					gate = out
					return
				}
				layer++
				for _, start := range []int{0, (n - 2) / 2, n - 2} {
					for pos := start; pos < start+2; pos++ {
						at := (len(t.input) + pos) * q.F
						for _, values := range [][]float32{gate[at : at+q.F], out[at : at+q.F]} {
							for _, v := range values {
								u := math.Float32bits(v)
								if u&0x7f800000 == 0x7f800000 {
									panic("invalid input")
								}
								checksum = 31*checksum + u
								rows = binary.LittleEndian.AppendUint32(rows, u)
							}
						}
					}
				}
				gate = nil
			}
			r.forward(ids, 1)
			if layer != q.L || gate != nil {
				panic("incomplete trace")
			}
		}
	}
	if cases != 5 || len(rows) != count*q.F*8 {
		panic("record count")
	}
	rows = binary.LittleEndian.AppendUint32(rows, count)
	rows = binary.LittleEndian.AppendUint32(rows, checksum)
	if err := os.WriteFile("build/qwen-15tps/arm-test/gate.bin", rows, 0600); err != nil {
		panic(err)
	}
	fmt.Printf("QW41 C reference: %d prompts x %d layers x 6 rows x %d = %d gate/up pairs, sha256=%x\n", cases, q.L, q.F, count*q.F, sha256.Sum256(rows))
}
