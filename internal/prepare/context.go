package prepare

import (
	"fmt"
	"slices"

	"github.com/ieee0824/pi-llm/internal/replay"
)

// Each case is [preceding IDs, correct ID, alternative ID (0 for free prediction)].
type probe [3]any

func contextCases(data [][]int, books []string, ids map[string]int) error {
	results := map[string][]probe{}
	add := func(key string, x []int, y, alt int) { results[key] = append(results[key], probe{x, y, alt}) }
	var contexts [][]int
	var targets []int
	for _, r := range data[:256] {
		for j := 56; j < 64; j++ {
			contexts = append(contexts, r[j-55:j])
			targets = append(targets, r[j])
		}
	}
	rng := replay.NewRandom(746)
	for i, x := range contexts {
		y := targets[i]
		for _, k := range []int{1, 3, 7, 15, 31, 55} {
			add(fmt.Sprint("last", k), x[55-k:], y, 0)
		}
		for _, k := range []int{7, 31} {
			add(fmt.Sprint("swap", k), slices.Concat(contexts[(i+1024)%2048][:55-k], x[55-k:]), y, 0)
		}
		add("shuffle7", append(rng.Sample(x[:48], 48), x[48:]...), y, 0)
	}
	enc := func(t string) []int { return encode(t, ids, 6, 0) }
	colors := []rune("赤青白黒緑黄紫金銀")
	for _, n := range []int{0, 8, 24, 40} {
		for _, r := range data[:64] {
			idx := rng.Sample([]int{0, 1, 2, 3, 4, 5, 6, 7, 8}, 2)
			for i := range 2 {
				c, d := string(colors[idx[i]]), string(colors[idx[1-i]])
				fill := r[1 : 1+n]
				add(fmt.Sprint("echo", n), slices.Concat(enc("太郎の箱は"+c+"。"), fill, enc("太郎の箱は")), ids[c], ids[d])
				prefix := slices.Concat(enc("太郎の箱は"+c+"。花子の箱は"+d+"。"), fill)
				add(fmt.Sprint("bind", n), slices.Concat(prefix, enc("太郎の箱は")), ids[c], ids[d])
				add(fmt.Sprint("bind", n), slices.Concat(prefix, enc("花子の箱は")), ids[d], ids[c])
			}
		}
	}
	var chunks [][]int
	for _, s := range books {
		row := encode(s, ids, 2, 3)
		for len(row) >= 112 {
			chunks = append(chunks, row[:112])
			row = row[112:]
		}
	}
	shuffle(replay.NewRandom(111), chunks)
	if len(chunks) < 96 {
		return fmt.Errorf("insufficient long contexts")
	}
	for i, x := range chunks {
		for _, k := range []int{7, 55, 111} {
			add(fmt.Sprint("long", k), x[111-k:111], x[111], 0)
		}
		add("swap55", slices.Concat(chunks[(i+len(chunks)/2)%len(chunks)][:56], x[56:111]), x[111], 0)
	}
	rng = replay.NewRandom(721)
	names := []string{"太郎", "一郎", "次郎", "三郎"}
	for _, n := range []int{0, 8, 24, 40, 96} {
		for _, x := range chunks[:96] {
			pair := rng.Sample([]int{0, 1, 2, 3}, 2)
			for i := range 2 {
				a, b := names[pair[i]], names[pair[1-i]]
				h := slices.Concat(enc("私の名前は「"+a+"」です。"), x[:n], enc("私の名前は「"))
				if len(h) != n+12 || h[4] != ids[a] {
					return fmt.Errorf("invalid name probe %s", a)
				}
				add(fmt.Sprint("name", n), h, ids[a], ids[b])
			}
		}
	}
	return saveJSON("context/cases", results)
}
