//go:build pixelsampler && cgo

package train

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Exploratory paired analysis. Keep the three sampling seeds together
// when resampling prompts. Do not treat overlapping trigrams as iid.
func TestSamplingAnalysis(t *testing.T) {
	if os.Getenv("PIXEL_COMPARE") == "" {
		t.Skip("run TestPixelSampling first")
	}
	t.Chdir("../..")
	var prior, extra, test []string
	_, _, _, e := pixelWindowsFollowup(&prior, 6, 1024, &extra, &test, 640)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile("build/pixel-samples.tsv")
	if e != nil {
		t.Fatal(e)
	}
	type scores [3]float64
	by := map[string][]scores{}
	seen := map[string]bool{}
	local := map[string][4]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		f := strings.Split(line, "\t")
		id, e := strconv.Atoi(f[2])
		if e != nil {
			t.Fatal(e)
		}
		if id < 0 {
			continue
		}
		key := strings.Join(f[:3], " ")
		if seen[key] {
			t.Fatal("duplicate", key)
		}
		seen[key] = true
		m := f[0]
		if by[m] == nil {
			by[m] = make([]scores, 128)
		}
		truth := []rune(test[512+id])
		r := []rune(f[4])
		if string(truth[:4]) != f[3] || len(r) != 96 {
			t.Fatal(key)
		}
		runs := 3.
		if m == "greedy" || m == "penalty" {
			runs = 1
		}
		rep, loop := decodeMetrics(f[4])
		s := &by[m][id]
		s[0] += float64(rep) / 94 / runs
		if loop {
			s[1] += 1 / runs
		}
		if r[0] == truth[4] {
			s[2] += 1 / runs
		}
		parts := local[m]
		for j := range 4 {
			n, _ := decodeMetrics(string(r[j*24 : (j+1)*24]))
			parts[j] += n
		}
		local[m] = parts
	}
	if len(seen) != 14*128 {
		t.Fatal("incomplete")
	}
	for _, p := range samplingCases {
		n := 128 * 22
		if p.temperature != 0 {
			n *= 3
		}
		fmt.Print(p.name)
		for _, v := range local[p.name] {
			fmt.Printf(" %.2f", 100*float64(v)/float64(n))
		}
		fmt.Println()
	}
	for _, ref := range []string{"greedy", "top20"} {
		rng := rand.New(rand.NewPCG(42, 44))
		var d [3][]float64
		for range 10000 {
			var sums scores
			for range 128 {
				i := rng.IntN(128)
				for j := range sums {
					sums[j] += by["combined"][i][j] - by[ref][i][j]
				}
			}
			for j, v := range sums {
				d[j] = append(d[j], v*100/128)
			}
		}
		for j, v := range d {
			slices.Sort(v)
			fmt.Printf("combined minus %s metric%d [%.2f, %.2f]\n", ref, j, v[250], v[9749])
		}
	}
}
