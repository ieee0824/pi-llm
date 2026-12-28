//go:build nuc_targets

// Only the training objective and training-time hidden activations vary.
package main

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"time"
)

var seed uint64
var hard, dropout bool
var noise *rand.Rand

func activate(v float32) float32 {
	if !dropout {
		return max(v, 0)
	}
	if noise.Uint32()&7 == 0 {
		return 0
	}
	return max(v, 0) * (8.0 / 7.0)
}

func backward(v, gradient float32) float32 {
	if v <= 0 {
		return 0
	}
	if dropout {
		return gradient * (8.0 / 7.0)
	}
	return gradient
}

func target(p []float32, a, b int) {
	if hard {
		p[a] -= 1
		return
	}
	p[a] -= .9
	p[b] -= .1
}

func testTargets() {
	var rows [3]sample
	for i := range rows {
		rows[i].state[0] = float32(100 + i)
		rows[i].embedding[0] = float32(i + 1)
		rows[i].y = 10 + i
		rows[i].z = 20 + i
	}
	var c corpus
	c.appendRequest(rows[:], 0, false)
	c.appendRequest(rows[:1], 0, false)
	require(len(c.x) == 4*2*width && len(c.y) == 4)
	for i, j := range []int{0, 1, 2, 0} {
		require(c.x[i*2*width] == float32(100+j) && c.x[i*2*width+width] == float32(j+1))
		require(c.y[i] == 10+j && c.runner[i] == 20+j)
	}
	p := []float32{.5, .5}
	target(p, 0, 1)
	require(p[0] == float32(.5)-float32(.9) && p[1] == float32(.5)-float32(.1))
	hard = true
	p = []float32{.5, .5}
	target(p, 1, 0)
	require(p[0] == .5 && p[1] == -.5)
	require(activate(-1) == 0 && activate(7) == 7 && backward(0, 7) == 0 && backward(7, 7) == 7)
	dropout = true
	noise = rand.New(rand.NewPCG(42, 2048))
	ref := rand.New(rand.NewPCG(42, 2048))
	kept := 0
	for range 512 {
		y := activate(7)
		if ref.Uint32()&7 == 0 {
			require(y == 0 && backward(y, 7) == 0)
		} else {
			require(y == 8 && backward(y, 7) == 8)
			kept++
		}
	}
	require(kept > 0 && kept < 512)
	require(activate(-1) == 0 && backward(0, 7) == 0)
	fmt.Println("offset=0 targets masks gradients OK")
}

func main() {
	in = 2 * width
	if len(os.Args) == 2 && os.Args[1] == "test" {
		testTargets()
		return
	}
	require(len(os.Args) == 5)
	mode := os.Args[3]
	require(mode == "TN" || mode == "GN" || mode == "TD" || mode == "GD")
	hard, dropout = mode[0] == 'G', mode[1] == 'D'
	var err error
	seed, err = strconv.ParseUint(os.Args[4], 10, 64)
	must(err)
	require(seed == 42 || seed == 43)
	noise = rand.New(rand.NewPCG(seed, 2048))
	name := fmt.Sprintf("%s-%d", mode, seed)
	dest := os.Args[2] + "/" + name + ".bin"
	_, err = os.Stat(dest)
	require(os.IsNotExist(err))
	start := time.Now()
	var c corpus
	c.collect(os.Args[1], 0, false)
	require(len(c.y) == 25882)
	fmt.Printf("head=%s features=%d hidden=%d rows=%d epochs=16 seed=%d,15\n", name, in, hidden, len(c.y), seed)
	data := c.fit()
	require(len(data) == (in+out)*hidden*5/8+out*4)
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	must(err)
	_, err = f.Write(data)
	must(err)
	must(f.Close())
	fmt.Printf("head=%s bytes=%d sha256=%x elapsed=%s\n", name, len(data), sha256.Sum256(data), time.Since(start).Round(time.Second))
}
