// Package dot reproduces the pinned 2027-01-02 four-thread Q8 comparison.
// Synthetic and full-model trials use the same checks in live and replay mode.
package dot

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const (
	experiment = "experiments/2027-01-02-nuc-qwen4-fmatrix"
	dev        = "merge"
)

var names = []string{dev, "go", "rust", "routes"}
var inputs = map[string]struct {
	length, limit  int
	digest, prompt string
}{
	dev: {59, 64, "9f40cde6a708a4448eafded103996c2bfe14da315a2db74ab3e9a3614e62153f",
		"Implement merge_intervals(pairs) in Python. Return sorted disjoint closed intervals, merging overlaps and shared endpoints. Do not mutate the input. Include tests for nested intervals. Code only."},
	"go": {76, 96, "1b9174d3498b0560df964cfcf683303ad2033622e98a4892ea71310c24a5232f",
		"Write a Go function shortestPath(grid []string, from, to [2]int) [][2]int using BFS to return a shortest four-neighbor path including both endpoints. A '#' cell is blocked. Return nil if unreachable. Include a test. Code only."},
	"rust": {88, 96, "9375e443e0e32f34cea7c39fe239b46de2de0ecd53c9dabeafca00431c427a78",
		"Rustで、昇順の整数スライスの中で指定した値と一致する範囲を、二分探索を2回使って半開区間で返す関数を実装してください。該当しない場合は挿入位置の空区間を返し、空配列と重複のテストも付けてください。コードのみ。"},
	"routes": {4096, 96, "665dc2d7490f6578b8c717549be93569a1fe611e10f74271a2b3fbd25321e212", ""},
}

func routes() string {
	var b strings.Builder
	b.WriteString("Complete the Python module below. Implement earliest_arrival with a priority queue and predecessor map. Each directed link has an integer travel time in minutes. Ignore all links incident on a closed station. Return the total and a shortest itinerary, or None if unreachable. Provide the function and two tests only, without copying the table. Use only the standard library.\n\nLINKS = [\n")
	for i := range 250 {
		a := (37*i + 11) % 97
		fmt.Fprintf(&b, "    (\"S%02d\", \"S%02d\", %d),\n", a, (a+1+19*i%95)%97, 1+(i*53+i/13)%89)
	}
	b.WriteString("]\n\ndef earliest_arrival(start: str, end: str, closed: set[str]):\n")
	return b.String()
}

var suffix = []int{248046, 198, 248045, 74455, 198, 248068, 248069}

func sample(v *q4.Vocab, name string) (q4.Request, error) {
	x, ok := inputs[name]
	if !ok {
		return q4.Request{}, errors.New("unknown Q8 case")
	}
	if name == "routes" {
		x.prompt = routes()
	}
	ids, err := v.Encode(x.prompt, x.limit)
	if err != nil {
		return q4.Request{}, err
	}
	raw, err := json.Marshal(ids)
	if err != nil || len(ids) != x.length || q4.Digest(raw) != x.digest || !slices.Equal(ids[len(ids)-len(suffix):], suffix) {
		return q4.Request{}, fmt.Errorf("%s: unpinned input or changed template", name)
	}
	return q4.Request{IDs: ids, Limit: x.limit, Scores: true}, nil
}
