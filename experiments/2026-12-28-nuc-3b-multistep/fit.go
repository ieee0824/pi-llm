//go:build nuc_multistep

// Additional heads use exactly the same optimizer, packing and candidate
// budget as the original. build.sh extracts those methods into the build dir.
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
	"time"
)

const (
	width  = 2048
	hidden = 256
	mb     = 512
	out    = 1024
	pieces = 151665
)

var in int

type corpus struct {
	x         []float32
	y, runner []int
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func require(b bool) {
	if !b {
		panic("teacher record format or incorrect alignment")
	}
}

type sample struct {
	state     [width]float32
	embedding [width]float32
	y, z      int
}

// After predicting t0 we know h_{-1}, e(t0), but not h0. In a draft
// conditioned on t1 and t2 reuse only their tentative embeddings.
// In particular neither h0 nor the future runners are input features.
func (c *corpus) appendRequest(rows []sample, offset int, conditioned bool) {
	for i := 0; i+offset < len(rows); i++ {
		c.x = append(c.x, rows[i].state[:]...)
		c.x = append(c.x, rows[i].embedding[:]...)
		if conditioned {
			for k := 1; k <= offset; k++ {
				c.x = append(c.x, rows[i+k].embedding[:]...)
			}
		}
		c.y = append(c.y, rows[i+offset].y)
		c.runner = append(c.runner, rows[i+offset].z)
	}
}

// Preallocate once across manifests so the 8,192-column corpus has a
// single allocation. The original one-directory mode keeps the same order.
func (c *corpus) collect(dirs []string, offset int, conditioned bool) {
	groups := make([][][]int, len(dirs))
	count := 0
	for i, dir := range dirs {
		buf, err := os.ReadFile(dir + "/ids.json")
		must(err)
		must(json.Unmarshal(buf, &groups[i]))
		require(len(groups[i]) == []int{320, 512}[i])
		for _, seq := range groups[i] {
			require(len(seq) > 0 && len(seq) <= 112)
			count += max(0, len(seq)-1-offset)
		}
	}
	c.x = make([]float32, 0, in*count)
	for i, ids := range groups {
		c.readBatch(dirs[i], ids, offset, conditioned)
	}
	require(count == len(c.y) && len(c.x) == in*count)
}

func (c *corpus) readBatch(dir string, ids [][]int, offset int, conditioned bool) {
	f, err := os.Open(dir + "/records.bin")
	must(err)
	defer f.Close()
	b := bufio.NewReaderSize(f, 1<<20)
	u32 := func(data []byte) int { return int(binary.LittleEndian.Uint32(data)) }
	seen := make([]bool, len(ids))
	var header [12]byte
	var raw [4 * (2*width + 2)]byte
	for range ids {
		_, err := io.ReadFull(b, header[:])
		must(err)
		index, n, first := u32(header[:]), u32(header[4:]), u32(header[8:])
		require(index < len(ids) && !seen[index] && first == ids[index][0] && n+1 == len(ids[index]))
		seen[index] = true
		rows := make([]sample, n)
		for j := range rows {
			require(ids[index][j] < 151643)
			_, err := io.ReadFull(b, raw[:])
			must(err)
			r := &rows[j]
			for k, x := range [][]float32{r.state[:], r.embedding[:]} {
				for u := range x {
					v := math.Float32frombits(binary.LittleEndian.Uint32(raw[4*(k*width+u):]))
					require(!math.IsInf(float64(v), 0) && !math.IsNaN(float64(v)))
					x[u] = v
				}
				unit(x)
			}
			r.y, r.z = u32(raw[8*width:]), u32(raw[8*width+4:])
			require(r.y == ids[index][j+1] && r.y < pieces && r.z < pieces && r.y != r.z)
		}
		c.appendRequest(rows, offset, conditioned)
	}
	_, err = b.ReadByte()
	require(err == io.EOF)
}

func selfTest() {
	var rows [4]sample
	for i := range rows {
		rows[i].state[0], rows[i].embedding[0] = float32(i+1), float32(11+i)
		rows[i].y, rows[i].z = 101+i, 201+i
	}
	for _, offset := range []int{1, 2} {
		for _, cond := range []bool{false, true} {
			var c corpus
			c.appendRequest(rows[:], offset, cond)
			c.appendRequest(rows[:offset], offset, cond)
			require(slices.Equal(c.y, []int{101, 102, 103, 104}[offset:]))
			require(slices.Equal(c.runner, []int{201, 202, 203, 204}[offset:]))
			var markers []float32
			for i := 0; i < len(c.x); i += width {
				markers = append(markers, c.x[i])
			}
			var want []float32
			for i := 0; i < 4-offset; i++ {
				want = append(want, float32(i+1), float32(i+11))
				if cond {
					for j := 1; j <= offset; j++ {
						want = append(want, float32(i+j+11))
					}
				}
			}
			require(slices.Equal(markers, want))
		}
	}
	fmt.Println("request boundaries and conditioning OK")
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "test" {
		selfTest()
		return
	}
	// fit old_dir mode [python_dir output_dir]
	require(len(os.Args) == 3 || len(os.Args) == 5)
	dir, mode := os.Args[1], os.Args[2]
	sources := []string{dir}
	if len(os.Args) == 5 {
		sources = append(sources, os.Args[3])
		dir = os.Args[4]
	}
	require(slices.Contains([]string{"ind2", "ind3", "dep2", "dep3"}, mode))
	offset, cond := int(mode[3]-'1'), mode[:3] == "dep"
	in = 2 * width
	if cond {
		in += offset * width
	}
	dest := dir + "/" + mode + ".bin"
	_, err := os.Stat(dest)
	require(os.IsNotExist(err))
	start := time.Now()
	var c corpus
	c.collect(sources, offset, cond)
	fmt.Printf("head=%s features=%d hidden=%d rows=%d epochs=16 seed=42,15\n", mode, in, hidden, len(c.y))
	data := c.fit()
	require(len(data) == (in+out)*hidden*5/8+out*4)
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	must(err)
	_, err = f.Write(data)
	must(err)
	must(f.Close())
	fmt.Printf("head=%s bytes=%d sha256=%x elapsed=%s\n", mode, len(data), sha256.Sum256(data), time.Since(start).Round(time.Second))
}
