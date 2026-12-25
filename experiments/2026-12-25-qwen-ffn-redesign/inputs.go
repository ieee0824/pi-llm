//go:build ffncheck

// Get consecutive positions from an existing trace with the unchanged
// dense Mac reference. Do not store model data in the repository.
package main

import (
	"encoding/binary"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func main() {
	b, err := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if err != nil {
		panic(err)
	}
	m, err := q.Expand(b)
	if err != nil {
		panic(err)
	}
	r := reference{m: m}
	const path = "build/qwen-ffn-redesign/"
	name := "inputs.bin"
	prompt := traces("experiments/2026-12-25-qwen-15tps/read2-pair.log")[0]
	stop := 6
	if c := os.Getenv("FFN_CONFIRM"); c != "" {
		if len(c) != 1 || c[0] < '1' || c[0] > '3' {
			panic("invalid confirmation index")
		}
		ps := traces(path + "read2/confirm.log")
		if len(ps) != 3 {
			panic("missing prompt")
		}
		prompt = ps[c[0]-'1']
		stop = len(prompt.output)
		if stop < 2 || stop > 4 {
			panic("need two consecutive tokens")
		}
		name = "confirm-" + c + ".bin"
	}
	ids := slices.Concat(prompt.input, prompt.output[:stop])
	f, err := os.Create(path + name)
	if err != nil {
		panic(err)
	}
	written := 0
	r.observe = func(key string, x []float32, k int) {
		if !strings.Contains(key, ".mlp.") {
			return
		}
		part := []string{"gate", "up", "down"}[written%3]
		if key != q.Layer(written/3, "mlp."+part+"_proj.weight") || len(x) != k*len(ids) {
			panic("unexpected FFN layout")
		}
		if err := binary.Write(f, binary.LittleEndian, x[len(x)-2*k:]); err != nil {
			panic(err)
		}
		written++
	}
	r.forward(ids, 1)
	if written != q.L*3 || f.Close() != nil {
		panic("input capture")
	}
}
