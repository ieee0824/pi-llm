//go:build nuc_layers

// Uses the same training functions and packed layout as the released 3B guide.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"time"
)

const (
	width    = 2048
	hidden   = 256
	mb       = 512
	out      = 1024
	pieces   = 151665
	examples = 25882
)

var seed uint64
var in int
var forms = []string{"F", "E", "M", "D", "Z", "C"}

type corpus struct {
	x         []float32
	y, runner []int
}

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func check(ok bool) {
	if !ok {
		panic("invalid layer data")
	}
}

func extract(dst []float32, raw []byte, mode string) {
	word := func(k, j int) float32 {
		return math.Float32frombits(binary.LittleEndian.Uint32(raw[4*(k*width+j):]))
	}
	first := map[string]int{"F": 0, "E": 2, "M": 3, "D": 4, "C": 2, "Z": 2}[mode]
	for j := range width {
		idx := first
		if mode == "Z" {
			idx += j % 3
		}
		dst[j], dst[width+j] = word(idx, j), word(1, j)
		if mode == "C" {
			dst[2*width+j], dst[3*width+j] = word(3, j), word(4, j)
		}
	}
}

func (c *corpus) read(path string, answers [][]int, mode string) {
	f, err := os.Open(path)
	must(err)
	defer f.Close()
	b := bufio.NewReaderSize(f, 1<<20)
	var row [20*width + 16]byte
	u32 := func(p []byte) int { return int(binary.LittleEndian.Uint32(p)) }
	seen := make([]int, len(answers))
	c.x = make([]float32, examples*in)
	for i := range examples {
		_, err = io.ReadFull(b, row[:])
		must(err)
		q, j := u32(row[:]), u32(row[4:])
		y, z := u32(row[len(row)-8:]), u32(row[len(row)-4:])
		check(q < len(answers) && j == seen[q] && j+1 < len(answers[q]))
		check(answers[q][j] < 151643 && answers[q][j+1] == y && y < pieces && z < pieces && y != z)
		seen[q]++
		x := c.x[i*in:][:in]
		extract(x, row[8:len(row)-8], mode)
		for _, v := range x {
			check(!math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0))
		}
		for chunk := range slices.Chunk(x, width) {
			unit(chunk)
		}
		c.y = append(c.y, y)
		c.runner = append(c.runner, z)
	}
	for q, n := range seen {
		check(n == len(answers[q])-1)
	}
	_, err = b.ReadByte()
	check(err == io.EOF)
}

func selfTest() {
	var raw [20 * width]byte
	for i := range 5 * width {
		binary.LittleEndian.PutUint32(raw[4*i:], math.Float32bits(float32(i+1)))
	}
	for i, mode := range forms {
		var x [4 * width]float32
		extract(x[:], raw[:], mode)
		for j := range width {
			first := []int{0, 2, 3, 4, 2 + j%3, 2}[i]
			check(x[j] == float32(first*width+j+1) && x[width+j] == float32(width+j+1))
			if mode == "C" {
				check(x[2*width+j] == float32(3*width+j+1) && x[3*width+j] == float32(4*width+j+1))
			} else {
				check(x[2*width+j] == 0 && x[3*width+j] == 0)
			}
		}
	}
	fmt.Println("layer order and all dimensions OK")
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "test" {
		selfTest()
		return
	}
	check(len(os.Args) == 5 && slices.Contains(forms, os.Args[3]))
	dir, mode := os.Args[1], os.Args[3]
	ids, err := os.ReadFile(os.Args[2])
	must(err)
	var answers [][]int
	must(json.Unmarshal(ids, &answers))
	check(len(answers) == 320)
	seed, err = strconv.ParseUint(os.Args[4], 10, 64)
	must(err)
	check(seed == 42 || seed == 43)
	in = width * 2
	if mode == "C" {
		in = width * 4
	}
	name := fmt.Sprintf("%s-%d", mode, seed)
	start := time.Now()
	dest := dir + "/" + name + ".bin"
	_, err = os.Stat(dest)
	check(os.IsNotExist(err))
	var c corpus
	c.read(dir+"/layers.bin", answers, mode)
	fmt.Printf("head=%s features=%d rows=%d hidden=%d seed=%d,15\n", name, in, len(c.y), hidden, seed)
	data := c.fit()
	check(len(data) == (in+out)*hidden*5/8+out*4)
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	must(err)
	_, err = f.Write(data)
	must(err)
	must(f.Close())
	fmt.Printf("head=%s bytes=%d sha256=%x elapsed=%s\n", name, len(data), sha256.Sum256(data), time.Since(start).Round(time.Second))
}
