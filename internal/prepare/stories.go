package prepare

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ieee0824/pi-llm/internal/replay"
)

//go:embed stories.json
var templates []byte

type stories struct {
	Heroes, Places, Times, Colors, Cast, Sites, Days, Scenes, New []string
	NewCast                                                       []string `json:"new_cast"`
	NewDays                                                       []string `json:"new_days"`
	NewSites                                                      []string `json:"new_sites"`
	Plots                                                         [][]string
}

func shuffle[T any](r *replay.Random, a []T) {
	for i := len(a) - 1; i > 0; i-- {
		j := r.Below(i + 1)
		a[i], a[j] = a[j], a[i]
	}
}

func generate() (ja, wm, ten []string, err error) {
	var s stories
	if err = json.Unmarshal(templates, &s); err != nil {
		return
	}
	r := replay.NewRandom(42)
	pick := func(a []string) string { return a[r.Below(len(a))] }
	plot := func() string {
		p := s.Plots[r.Below(len(s.Plots))]
		return strings.ReplaceAll(p[0], "{c}", pick(s.Colors)) + strings.ReplaceAll(p[1], "{c}", pick(s.Colors)) + pick(p[2:])
	}
	set := map[string]bool{}
	for range 20000 {
		h, p, t := pick(s.Heroes), pick(s.Places), pick(s.Times)
		intro := pick([]string{t + h + "は", t + h + "が", h + "は" + p + "で", p + "で、" + h + "は", "むかしむかし、あるところに、" + h + "がいました。" + t + h + "は", p + "に" + h + "が住んでいました。" + t + h + "は", t + h + "は" + p + "で"})
		set[intro+plot()] = true
	}
	ja = slices.Sorted(maps.Keys(set))
	shuffle(replay.NewRandom(42), ja)
	r = replay.NewRandom(73)
	heroes, places, times := append(s.Cast, s.Heroes...), append(s.Sites, s.Places...), append(s.Days, s.Times...)
	for range 60000 {
		h, p, t := pick(heroes), pick(places), pick(times)
		scene := strings.ReplaceAll(pick(s.Scenes), "|", "")
		if r.Uniform() < .2 {
			scene = plot()
		}
		intro := pick([]string{t + h + "は", h + "は", t + h + "が", p + "で、" + h + "は", p + "に住む" + h + "は", "むかしむかし、あるところに、" + h + "がいました。" + h + "は", p + "に" + h + "が住んでいました。" + t + h + "は"})
		if utf8.RuneCountInString(intro+scene) < 112 {
			set[intro+scene] = true
		}
	}
	old := slices.Sorted(maps.Keys(set))
	wm = slices.Clone(old)
	shuffle(replay.NewRandom(42), wm)
	wm = wm[:33024]
	r = replay.NewRandom(409)
	shuffle(r, old)
	clear(set)
	for _, v := range old[:20480] {
		set[v] = true
	}
	heroes, places, times = append(s.NewCast, heroes...), append(s.NewSites, places...), append(s.NewDays, times...)
	for len(set) < 49408 {
		h, p, t := pick(heroes), pick(places), pick(times)
		intro := pick([]string{t + h + "は", p + "に住む" + h + "は", h + "は", p + "で、" + h + "は", p + "に" + h + "が住んでいました。" + t + h + "は", "むかしむかし、あるところに、" + h + "がいました。" + h + "は", t + h + "が", t + p + "で、" + h + "は"})
		parts := strings.Split(pick(s.New), "|")
		set[intro+parts[0]+pick(parts[1:])] = true
	}
	ten = slices.Sorted(maps.Keys(set))
	shuffle(r, ten)
	return
}

func alphabet(old []string, texts []string) []string {
	chars := map[rune]bool{}
	for _, t := range texts {
		for _, c := range t {
			chars[c] = true
		}
	}
	for _, t := range old {
		delete(chars, []rune(t)[0])
	}
	out := slices.Clone(old)
	for _, c := range slices.Sorted(maps.Keys(chars)) {
		out = append(out, string(c))
	}
	return out
}

// Stable frequency ties use first occurrence, matching Counter.most_common.
type counter struct {
	freq  map[string]int
	order []string
}

func (c *counter) add(k string, n int) {
	if c.freq == nil {
		c.freq = map[string]int{}
	}
	if c.freq[k] == 0 {
		c.order = append(c.order, k)
	}
	c.freq[k] += n
}

func (c *counter) ranked() []string {
	slices.SortStableFunc(c.order, func(a, b string) int { return c.freq[b] - c.freq[a] })
	return c.order
}

func lookup(v []string) map[string]int {
	m := map[string]int{}
	for i, s := range v {
		m[s] = i + 3
	}
	return m
}

func punctuation(c rune) bool { return strings.ContainsRune("、。「」！？", c) }
func trainTokens(v, texts []string) []string {
	freq := map[string]int{}
	for _, t := range texts {
		for _, p := range strings.FieldsFunc(t, punctuation) {
			freq[p]++
		}
	}
	type piece struct {
		row   []string
		count int
	}
	var chunks []piece
	for _, p := range slices.Sorted(maps.Keys(freq)) {
		chunks = append(chunks, piece{strings.Split(p, ""), freq[p]})
	}
	known := lookup(v)
	for len(v) < 4093 {
		var counts counter
		for _, p := range chunks {
			for i := 1; i < len(p.row); i++ {
				k := p.row[i-1] + p.row[i]
				if utf8.RuneCountInString(k) <= 6 && known[k] == 0 {
					counts.add(k, p.count)
				}
			}
		}
		before := len(v)
		for _, k := range counts.ranked() {
			if counts.freq[k] < 4 || len(v) == min(before+128, 4093) {
				break
			}
			known[k] = len(v) + 3
			v = append(v, k)
		}
		if before == len(v) {
			break
		}
		for j, p := range chunks {
			row := p.row[:0]
			for i := 0; i < len(p.row); {
				k := p.row[i]
				i++
				for i < len(p.row) && known[k+p.row[i]] != 0 {
					k += p.row[i]
					i++
				}
				row = append(row, k)
			}
			chunks[j].row = row
		}
	}
	return v
}

func encode(s string, ids map[string]int, limit, fallback int) []int {
	r := []rune(s)
	out := make([]int, 0, len(r))
	for len(r) > 0 {
		n := min(limit, len(r))
		for n > 1 && ids[string(r[:n])] == 0 {
			n--
		}
		id := ids[string(r[:n])]
		if id == 0 {
			id = fallback
		}
		out = append(out, id)
		r = r[n:]
	}
	return out
}

func saveJSON(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return save(path+".json", b)
}

func appendIDs(b []byte, row []int) []byte {
	for _, id := range row {
		b = le.AppendUint16(b, uint16(id))
	}
	return b
}

func corpus(books, fetch bool) error {
	ja, wm, ten, e := generate()
	if e != nil {
		return e
	}
	var v []string
	for _, src := range []struct {
		name         string
		texts        []string
		limit, width int
	}{{"ja", ja, 1, 112}, {"wm", wm, 1, 112}, {"ten", ten, 6, 64}} {
		name := src.name
		if name == "ten" {
			v = trainTokens(alphabet(v, ten[256:]), ten[256:])
			e = saveJSON("ten/tokens", v)
		} else {
			v = alphabet(v, src.texts)
			e = save(name+"/vocab.txt", []byte(strings.Join(v, "")))
		}
		if e != nil {
			return e
		}
		ids := lookup(v)
		rows := make([][]int, len(src.texts))
		var val []byte
		for i, t := range src.texts {
			seq := encode(t, ids, src.limit, 0)
			if len(seq) >= src.width || slices.Contains(seq, 0) {
				return fmt.Errorf("%s: invalid story %d", name, i)
			}
			if i < 256 {
				val = le.AppendUint16(appendIDs(val, seq), 2)
			}
			if name == "ten" {
				rows[i] = seq
			} else {
				row := make([]int, src.width+1)
				row[0] = 1
				copy(row[1:], seq)
				row[len(seq)+1] = 2
				rows[i] = row
			}
		}
		if e = saveJSON(name+"/rows", rows); e != nil {
			return e
		}
		if e = save(name+"/validation.u16", val); e != nil {
			return e
		}
		fmt.Printf("%s: %d rows, %d tokens in vocabulary\n", name, len(rows), len(v))
	}
	if books {
		return literature(v, ten[256:4352], fetch)
	}
	return nil
}
