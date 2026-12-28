//go:build nuc_context

// In a teacher row the embedding for the current token is available,
// as is the state that produced it. Restrict both extra inputs to the past.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"
)

var seed uint64
var lag int

func (c *corpus) appendRequest(rows []sample) {
	for i := 2; i < len(rows); i++ {
		c.x = append(c.x, rows[i].state[:]...)
		for k := 0; k <= lag; k++ {
			c.x = append(c.x, rows[i-k].embedding[:]...)
		}
		c.y = append(c.y, rows[i].y)
		c.runner = append(c.runner, rows[i].z)
	}
}

func selfTest() {
	var rows [4]sample
	for i := range rows {
		rows[i].state[0], rows[i].embedding[0] = float32(i+1), float32(11+i)
		rows[i].y, rows[i].z = 101+i, 201+i
	}
	for lag = 0; lag <= 2; lag++ {
		var c corpus
		c.appendRequest(rows[:])
		c.appendRequest(rows[:2])
		c.appendRequest(rows[:3])
		require(slices.Equal(c.y, []int{103, 104, 103}))
		require(slices.Equal(c.runner, []int{203, 204, 203}))
		var markers, want []float32
		for i := 0; i < len(c.x); i += width {
			markers = append(markers, c.x[i])
		}
		for _, r := range [][]float32{{3, 13, 12, 11}, {4, 14, 13, 12}, {3, 13, 12, 11}} {
			want = append(want, r[:2+lag]...)
		}
		require(slices.Equal(markers, want))
	}
	fmt.Println("request boundaries, lag 0/1/2, current labels OK")
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "test" {
		selfTest()
		return
	}
	require(len(os.Args) == 5)
	var err error
	lag, err = strconv.Atoi(os.Args[3])
	must(err)
	seed, err = strconv.ParseUint(os.Args[4], 10, 64)
	must(err)
	require(lag >= 0 && lag <= 2 && (seed == 42 || seed == 43))
	in = width * (2 + lag)
	name := fmt.Sprintf("lag%d-%d", lag, seed)
	dest := os.Args[2] + "/" + name + ".bin"
	_, err = os.Stat(dest)
	require(os.IsNotExist(err))
	start := time.Now()
	var c corpus
	c.collect(os.Args[1])
	require(len(c.y) == 25242)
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
