//go:build nuc_pyguide

// The original MLP and optimizer are included by build.sh. Read only
// training data. Preserve the MLX batched sequence order recorded on disk.
package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
)

const (
	width  = 2048
	hidden = 256
	in     = width * 2
	out    = 1024
	mb     = 512
	pieces = 151665
)

type batch struct {
	dir  string
	ids  [][]int
	take func(int) bool
}

func check(e error) {
	if e != nil {
		panic(e)
	}
}

func require(v bool) {
	if !v {
		panic("teacher shape, label, alignment or output size")
	}
}

func dataset(dir string, n int, take func(int) bool) batch {
	raw, e := os.ReadFile(filepath.Join(dir, "ids.json"))
	check(e)
	var ys [][]int
	check(json.Unmarshal(raw, &ys))
	require(len(ys) == n)
	for _, q := range ys {
		require(len(q) > 0 && len(q) <= 112)
		for j, t := range q {
			require(t >= 0 && t < pieces)
			if j+1 < len(q) {
				require(t < 151643)
			}
		}
	}
	return batch{dir, ys, take}
}

func (b *batch) collect(c *corpus) {
	f, e := os.Open(filepath.Join(b.dir, "records.bin"))
	check(e)
	defer f.Close()
	seen := make(map[int]bool)
	var buf [4 * (in + 2)]byte
	for range b.ids {
		_, e := io.ReadFull(f, buf[:12])
		check(e)
		word := func(i int) int { return int(binary.LittleEndian.Uint32(buf[i*4:])) }
		id, n, first := word(0), word(1), word(2)
		require(id < len(b.ids) && !seen[id])
		seen[id] = true
		ids := b.ids[id]
		require(n+1 == len(ids) && first == ids[0])
		for i := range n {
			_, e = io.ReadFull(f, buf[:])
			check(e)
			y, z := word(in), word(in+1)
			require(y == ids[i+1] && y != z && z < pieces)
			if !b.take(id) {
				continue
			}
			x := c.x[len(c.y)*in:][:in]
			for j := range x {
				v := math.Float32frombits(uint32(word(j)))
				require(!math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0))
				x[j] = v
			}
			unit(x[:width])
			unit(x[width:])
			c.y = append(c.y, y)
			c.runner = append(c.runner, z)
		}
	}
	_, e = f.Read(buf[:1])
	require(e == io.EOF)
}

func main() {
	if len(os.Args) != 3 {
		panic("mode output.bin")
	}
	start := time.Now()
	mode := os.Args[1]
	all := func(int) bool { return true }
	var batches []batch
	if mode == "mix" || mode == "control" {
		batches = append(batches, dataset(os.Getenv("NUC_STEP_HEADS"), 320, all))
	}
	if mode == "mix" || mode == "py" || mode == "py320" {
		take := func(i int) bool { return mode != "py320" || i%16 < 10 }
		batches = append(batches, dataset(os.Getenv("NUC_PYTRAIN"), 512, take))
	}
	require(len(batches) > 0)
	prompts, rows := 0, 0
	for _, b := range batches {
		for i, q := range b.ids {
			if b.take(i) {
				prompts++
				rows += len(q) - 1
			}
		}
	}
	require(rows > 0 && rows <= prompts*111)
	fmt.Printf("mode=%s prompts=%d rows=%d width=%d hidden=%d classes=%d epochs=16 seed=42,15\n", mode, prompts, rows, in, hidden, out)
	var c corpus
	c.x = make([]float32, in*rows)
	for _, b := range batches {
		b.collect(&c)
	}
	require(len(c.y) == rows)
	trained := c.fit()
	require(len(trained) == 823296)
	f, err := os.OpenFile(os.Args[2], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	check(err)
	_, err = f.Write(trained)
	check(err)
	check(f.Close())
	fmt.Printf("mode=%s bytes=%d sha256=%x elapsed=%s\n", mode, len(trained), sha256.Sum256(trained), time.Since(start))
}
