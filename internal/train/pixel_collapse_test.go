//go:build pixelsampler && cgo

package train

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

func collapseBooks(t *testing.T) []string {
	const root = "build/prepare/hundred/"
	var books []struct{ ID, Split string }
	raw, e := os.ReadFile(root + "manifest.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(raw, &books); e != nil {
		t.Fatal(e)
	}
	var out []string
	for _, b := range books {
		if b.Split == "test" {
			data, e := os.ReadFile(root + "books/" + b.ID + ".txt")
			if e != nil {
				t.Fatal(e)
			}
			out = append(out, strings.ReplaceAll(string(data), "\n", ""))
		}
	}
	if len(out) != 5 {
		t.Fatal("split")
	}
	return out
}

func TestCollapseProbe(t *testing.T) {
	path := os.Getenv("PIXEL_COMPARE")
	if path == "" {
		t.Skip("set PIXEL_COMPARE")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(path)
	if e != nil {
		t.Fatal(e)
	}
	var texts [][]symbol
	for _, book := range collapseBooks(t) {
		var chunk []symbol
		count := 0
		for _, r := range book {
			id, ok := c.ids[r]
			if !ok {
				chunk = nil
				continue
			}
			chunk = append(chunk, symbol{id, -1, -1, -1})
			if len(chunk) == 97 {
				texts = append(texts, chunk)
				chunk = nil
				count++
				if count == 8 {
					break
				}
			}
		}
		if count != 8 {
			t.Fatalf("found %d spans", count)
		}
	}
	type row struct{ bits, hits, peak, entropy float64 }
	for _, free := range []bool{false, true} {
		for _, local := range []bool{false, true} {
			var sums [6]row
			for _, truth := range texts {
				seq := slices.Clone(truth)
				d := decoder(m, c)
				for i := 0; i < 96; i++ {
					if local && d.pos == 16 {
						d = decoder(m, c)
						for _, z := range seq[i-8 : i] {
							d.push(z)
						}
					}
					h := d.push(seq[i])
					scores := (&tape{eval: true}).linear(m.emb, h).x[256:]
					best := slices.Index(scores, slices.Max(scores))
					softmax(scores)
					s := &sums[i/16]
					s.peak += float64(scores[best])
					for _, p := range scores {
						if p > 0 {
							s.entropy -= float64(p) * math.Log2(float64(p))
						}
					}
					if !free {
						s.bits -= math.Log2(float64(scores[truth[i+1][0]-256]))
						if best+256 == truth[i+1][0] {
							s.hits++
						}
					} else if i >= 3 {
						seq[i+1][0] = best + 256
					}
				}
			}
			n := float64(len(texts) * 16)
			for j, s := range sums {
				fmt.Printf("free=%t local=%t end=%d bits=%.3f hits=%.2f peak=%.2f entropy=%.3f\n", free, local, (j+1)*16, s.bits/n, s.hits*100/n, s.peak*100/n, s.entropy/n)
			}
		}
	}
}

type fixCase struct {
	pixelSampling
	local, suffix bool
}

var fixes = []fixCase{
	{pixelSampling{"greedy", 0, 0, 1}, false, false},
	{pixelSampling{"combined", .8, 20, 1.15}, false, false},
	{pixelSampling{"local", .8, 20, 1.15}, true, false},
	{pixelSampling{"repair", .8, 20, 1}, true, true},
	{pixelSampling{"cool", .55, 8, 1}, true, true},
}

func TestCollapseExamples(t *testing.T) {
	path := os.Getenv("PIXEL_COMPARE")
	if path == "" {
		t.Skip("set PIXEL_COMPARE")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range fixes[2:] {
		for _, q := range []string{"吾輩は猫である。", "雨の降る夜", "ある日の朝、", "私はその時、"} {
			fmt.Println(p.name, q+p.continueText(m, c, q, 42, 113-len(c.encode(q)), p.local, p.suffix))
		}
	}
}

type grams map[[3]rune]bool

func (g grams) miss(r []rune) int {
	n := 0
	for j := 2; j < len(r); j++ {
		if !g[[3]rune(r[j-2:j+1])] {
			n++
		}
	}
	return n
}

func confirmSpans(t *testing.T, c pixelCodec) ([][]rune, grams) {
	const root = "build/prepare/hundred/"
	var books []struct {
		ID, Split   string
		Start, Used int
	}
	b, e := os.ReadFile(root + "manifest.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(b, &books); e != nil {
		t.Fatal(e)
	}
	var tails [][]rune
	train := map[string]bool{}
	g := grams{}
	for _, book := range books {
		if book.Split != "train" {
			continue
		}
		raw, e := os.ReadFile(root + "books/" + book.ID + ".txt")
		if e != nil {
			t.Fatal(e)
		}
		r := []rune(strings.ReplaceAll(string(raw), "\n", ""))
		end := book.Start + book.Used
		for j := book.Start; j+3 <= end; j++ {
			g[[3]rune(r[j:j+3])] = true
			if j+17 <= end {
				train[string(r[j:j+17])] = true
			}
		}
		tails = append(tails, r[end:])
	}
	var out [][]rune
	for _, r := range tails {
		start := -1
		var pair [][]rune
		for i, x := range r {
			if _, ok := c.ids[x]; !ok {
				start = i
				continue
			}
			if i-start >= 17 && train[string(r[i-16:i+1])] {
				start = i - 16
			}
			if i-start == 100 {
				pair = append(pair, r[start+1:i+1])
				start = i
				if len(pair) == 2 {
					break
				}
			}
		}
		if len(pair) == 2 {
			out = append(out, pair...)
			if len(out) == 64 {
				break
			}
		}
	}
	if len(out) != 64 {
		t.Fatalf("only %d spans", len(out))
	}
	seen := map[string]bool{}
	for _, r := range out {
		if seen[string(r)] {
			t.Fatal("duplicate")
		}
		seen[string(r)] = true
	}
	return out, g
}

func TestCollapseConfirm(t *testing.T) {
	path := os.Getenv("PIXEL_COMPARE")
	if path == "" {
		t.Skip("set PIXEL_COMPARE")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(path)
	if e != nil {
		t.Fatal(e)
	}
	spans, g := confirmSpans(t, c)
	f, e := os.Create("build/collapse.tsv")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	fmt.Fprintln(f, "mode\tid\tprompt\tcontinuation")
	var csv strings.Builder
	fmt.Fprintln(&csv, "mode,id,early_missing,late_missing,repeats,loop,late_hits,late_bits")
	for _, p := range append([]fixCase{{pixelSampling: pixelSampling{name: "truth"}}}, fixes[:4]...) {
		type result struct {
			early, late, rep, loops, hits int
			bits                          float64
			text                          string
		}
		results := make([]result, len(spans))
		var wg sync.WaitGroup
		for w := range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := w; i < len(spans); i += 4 {
					r := spans[i]
					v := &results[i]
					if p.name == "truth" {
						v.text = string(r[4:])
					} else {
						v.text = p.continueText(m, c, string(r[:4]), 42+uint32(i)*65537, 96, p.local, p.suffix)
					}
					if p.name == "combined" || p.name == "repair" {
						seq := c.encode(string(r))
						d := decoder(m, c)
						for j := 0; j < 99; j++ {
							var h vec
							d, h = pushWindow(d, seq[:j+1], p.local)
							if j < 51 {
								continue
							}
							logits := (&tape{eval: true}).linear(m.emb, h).x[256:]
							target := seq[j+1][0] - 256
							if slices.Index(logits, slices.Max(logits)) == target {
								v.hits++
							}
							softmax(logits)
							v.bits -= math.Log2(float64(logits[target]))
						}
					}
					gen := []rune(v.text)
					v.early = g.miss(gen[:48])
					v.late = g.miss(gen[48:])
					n, loop := decodeMetrics(v.text)
					v.rep = n
					if loop {
						v.loops++
					}
				}
			}()
		}
		wg.Wait()
		var sum result
		for i, v := range results {
			fmt.Fprintf(f, "%s\t%d\t%s\t%s\n", p.name, i, string(spans[i][:4]), v.text)
			fmt.Fprintf(&csv, "%s,%d,%d,%d,%d,%d,", p.name, i, v.early, v.late, v.rep, v.loops)
			if p.name == "combined" || p.name == "repair" {
				fmt.Fprintf(&csv, "%d,%.6f\n", v.hits, v.bits)
			} else {
				fmt.Fprintln(&csv, ",")
			}
			sum.early += v.early
			sum.late += v.late
			sum.rep += v.rep
			sum.loops += v.loops
			sum.hits += v.hits
			sum.bits += v.bits
		}
		fmt.Printf("%s early %.2f late %.2f repeats %.2f loops %d hits %.2f bits %.3f\n", p.name, float64(sum.early)*100/(46*64), float64(sum.late)*100/(46*64), float64(sum.rep)*100/(94*64), sum.loops, float64(sum.hits)*100/(48*64), sum.bits/(48*64))
	}
	if e := os.WriteFile("build/collapse.csv", []byte(csv.String()), 0644); e != nil {
		t.Fatal(e)
	}
}

func TestSuffixGuard(t *testing.T) {
	var s sampleState
	p := pixelSampling{penalty: 1}
	for k := 1; k <= 4; k++ {
		s.start(42)
		for i := 0; i < 4*k; i++ {
			scores := make([]float32, 8)
			scores[i%k] = 1000
			id := s.pick(scores, p, true)
			if (id == i%k) != (i < 4*k-1) {
				t.Fatalf("period %d, index %d: got %d", k, i, id)
			}
		}
	}
	// Matching the last two characters should penalize only their known continuation.
	s.start(42)
	for _, i := range []int{1, 2, 3, 1, 2} {
		scores := make([]float32, 8)
		scores[i] = 10
		s.pick(scores, p, true)
	}
	scores := []float32{0, 1, 0, 1.5, 0, 0, 0, 0}
	if s.pick(scores, p, true) != 1 || scores[1] != 1 || scores[3] != float32(1.5-0.8) {
		t.Fatal(scores)
	}
	s.start(42)
	if s.pick([]float32{0, 1, 0, 1.5, 0, 0, 0, 0}, p, true) != 3 {
		t.Fatal("stale penalty")
	}
}

func TestRepairARM(t *testing.T) {
	path := os.Getenv("PIXEL_COMPARE")
	if path == "" {
		t.Skip("set PIXEL_COMPARE and build ARM log")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(path)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("build/repair/qemu.log")
	if e != nil {
		t.Fatal(e)
	}
	log := strings.ReplaceAll(string(raw), "\r", "")
	p := fixes[3]
	for _, q := range []string{"吾輩は猫である。", "雨の降る夜"} {
		n := 113 - len(c.encode(q))
		v := p.continueText(m, c, q, 42, n, p.local, p.suffix)
		if !strings.Contains(log, "\n"+q+v+"\n[stats tokens="+fmt.Sprint(n)+" ") {
			t.Fatalf("ARM mismatch %s", q)
		}
	}
	for _, q := range []string{"猫", strings.Repeat("の", 80), strings.Repeat("の", 15) + "🦊"} {
		n := 113 - len(c.encode(q))
		v := p.continueText(m, c, q, 42, n, p.local, p.suffix)
		if _, loop := decodeMetrics(v); loop || len([]rune(v)) != n {
			t.Fatal(q, v)
		}
	}
}
