//go:build qwenstudy

package main

import (
	"crypto/sha256"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
)

func basisStudy() {
	var b []float32
	load("basis-fit", &b)
	var raw []byte
	for _, x := range b[:128*d] {
		raw = q.LE.AppendUint32(raw, math.Float32bits(x))
	}
	if len(raw) != 128*d*4 {
		panic("basis size")
	}
	check(os.WriteFile(work+"/basis128.bin", raw, 0644))
	fmt.Printf("source=basis-fit bytes=%d sha256=%x\n", len(raw), sha256.Sum256(raw))
}
