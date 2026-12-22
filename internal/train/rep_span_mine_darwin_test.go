//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// Mark the later occurrence. If two windows overlap, avoid discouraging
// positions still inside the first occurrence. Only generated text counts.
func rsSites(o ulOutput) (int, int) {
	marked := make([]bool, len(o.text))
	first := map[[4]rune]int{}
	for i := 0; i+4 <= len(o.text); i++ {
		word := [4]rune(o.text[i : i+4])
		if old, seen := first[word]; seen {
			for j := max(old+4, i); j < i+4; j++ {
				marked[j] = true
			}
		} else {
			first[word] = i
		}
	}
	pick := func(exclude, separation int) int {
		best := -1
		for j, v := range marked {
			if !v || exclude >= 0 && max(j-exclude, exclude-j) < separation {
				continue
			}
			if best < 0 || o.margin[j] < o.margin[best] {
				best = j
			}
		}
		return best
	}
	a := pick(-1, 0)
	b := pick(a, 4)
	if b < 0 {
		b = pick(a, 1)
	}
	if a < 0 || b < 0 {
		return -1, -1
	}
	return min(a, b), max(a, b)
}

func rsMine(m *model, c pixelCodec, openings [][]symbol, seed, block int) ([][]ulNegative, ulMined) {
	if len(openings) != 256 {
		panic("prompt count")
	}
	var info ulMined
	generated := make([]ulOutput, len(openings))
	pgParallel(len(openings), func(i int) { generated[i] = ulGenerate(m, c, openings[i]) })
	h := sha256.New()
	var choices [2][]int
	examples := make([]ulNegative, len(generated))
	for i, o := range generated {
		a, b := rsSites(o)
		fmt.Fprintf(h, "%d,%s,%d,%d\n", i, string(o.text), a, b)
		if a < 0 {
			continue
		}
		examples[i] = ulMark(o.tokens, ulPrefix+a, ulPrefix+b)
		choices[i/128] = append(choices[i/128], i)
	}
	info.Completions = fmt.Sprintf("%x", h.Sum(nil))
	info.Candidates = [2]int{len(choices[0]), len(choices[1])}
	scheduled := make([][]ulNegative, 256)
	if len(choices[0])+len(choices[1]) == 0 {
		return scheduled, info
	}
	var indices [2][]int
	for k, list := range choices {
		if len(list) == 0 {
			list = choices[1-k]
		}
		rng := rand.New(rand.NewPCG(20261222, uint64(seed*100+block*2+k)))
		for len(indices[k]) < 256 {
			for _, i := range rng.Perm(len(list)) {
				indices[k] = append(indices[k], list[i])
			}
		}
	}
	seen := map[int]bool{}
	h.Reset()
	for j := range scheduled {
		for k := range 2 {
			id := indices[k][j]
			seen[id] = true
			fmt.Fprintf(h, "%d\n", id)
			scheduled[j] = append(scheduled[j], examples[id])
			info.Used[id/128]++
			info.Penalties += 2
		}
	}
	info.Unique = len(seen)
	info.Order = fmt.Sprintf("%x", h.Sum(nil))
	return scheduled, info
}

// Queues always contain the original, unmixed examples. Draw from each
// previous block in turn, advancing separate cursors for both sources.
type rsQueue struct {
	rows   [][]ulNegative
	cursor [2]int
	block  int
}

func rsMix(now [][]ulNegative, previous []rsQueue, block int) ([][]ulNegative, [4]int) {
	var picks [4]int
	if len(now) != 256 || block < 0 || block >= 4 {
		panic("span block")
	}
	if len(now[0]) == 0 {
		return now, picks
	}
	if len(previous) == 0 {
		picks[block] = 512
		return now, picks
	}
	mixed := make([][]ulNegative, len(now))
	for j := range mixed {
		p := &previous[(j/2)%len(previous)]
		doc := j % 2
		mixed[j] = slices.Clone(now[j/2])
		mixed[j][doc] = p.rows[p.cursor[doc]%len(p.rows)][doc]
		p.cursor[doc]++
		picks[p.block]++
		picks[block]++
	}
	return mixed, picks
}
func TestRepSpanSites(t *testing.T) {
	for _, v := range []struct {
		line string
		weak int
		a, b int
	}{
		{"雨の中を歩く。", -1, -1, -1},
		{"その時、その時、", -1, 4, 5},
		{"その時、その時、その時、", 7, 7, 11},
		{"その時、雨。その時、", 8, 6, 8},
		{"あいうあいう", -1, -1, -1},
		{"あいうあいうあいう", -1, 4, 8},
		{"ほほほほほ", -1, -1, -1},
		{"ほほほほほほ", -1, 4, 5},
		{"あおあおあお", -1, 4, 5},
	} {
		text := []rune(v.line)
		margins := make([]float64, len(text))
		if v.weak >= 0 {
			margins[v.weak] = -1
		}
		a, b := rsSites(ulOutput{text: text, margin: margins})
		if a != v.a || b != v.b {
			t.Errorf("%s got %d,%d want %d,%d", v.line, a, b, v.a, v.b)
		}
	}
	for p := 1; p <= 16; p++ {
		line := make([]rune, max(6, 3*p))
		for i := range line {
			line[i] = rune(100 + i%p)
		}
		a, b := rsSites(ulOutput{text: line, margin: make([]float64, len(line))})
		if a < 0 || a >= b {
			t.Fatal(p, a, b)
		}
	}
}
func TestRepSpanReplay(t *testing.T) {
	var history []rsQueue
	for b := range 4 {
		rows := make([][]ulNegative, 256)
		for j := range rows {
			for d := range 2 {
				rows[j] = append(rows[j], ulNegative{Input: []symbol{{b, j, d, -1}}})
			}
		}
		hash := crHash(rows)
		mixed, picks := rsMix(rows, history, b)
		want := [4][4]int{{512, 0, 0, 0}, {256, 256, 0, 0}, {128, 128, 256, 0}, {86, 86, 84, 256}}
		if picks != want[b] || hash != crHash(rows) {
			t.Fatal(picks)
		}
		for j, pair := range mixed {
			for d, e := range pair {
				meta := e.Input[0]
				if d != meta[2] || b > 0 && (d == j%2) != (meta[0] < b) {
					t.Fatal(b, j, d, meta)
				}
			}
		}
		history = append(history, rsQueue{rows: rows, block: b})
	}
	none := make([][]ulNegative, 256)
	if _, hits := rsMix(none, history, 3); hits != [4]int{} {
		t.Fatal(hits)
	}
}
