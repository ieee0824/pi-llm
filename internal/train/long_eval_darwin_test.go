//go:build darwin && cgo && metal

package train

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type longSource struct {
	ID, Author, Split, Name, SHA256 string
	Chars, Start, Used              int
}

const originalRoot = "build/prepare/hundred/"
const moreRoot = nightRoot + "library/"

func readLongManifest(path string) []longSource {
	var books []longSource
	b, e := os.ReadFile(path)
	mustWiki(e)
	mustWiki(json.Unmarshal(b, &books))
	return books
}
func readLongText(dir, id string) []rune {
	if !validBookID(id) {
		panic("invalid book")
	}
	b, e := os.ReadFile(dir + id + ".txt")
	mustWiki(e)
	return []rune(strings.ReplaceAll(string(b), "\n", ""))
}

type longPassage struct {
	book  string
	group string
	seq   []symbol
}

func longDevelopment(c pixelCodec) []longPassage {
	var samples []longPassage
	for _, b := range readLongManifest(originalRoot + "manifest.json") {
		if b.Split != "test" {
			continue
		}
		r := readLongText(originalRoot+"books/", b.ID)
		for i := range 6 {
			start := i * (len(r) - 513) / 6
			seq := c.encode(string(r[start : start+513]))[:513]
			samples = append(samples, longPassage{b.ID, b.Author, seq})
		}
	}
	return samples
}

// Remove any held-out passage sharing a contiguous 17-character string
// with the training sources. Index only the small candidate side.
func longUnseen(c pixelCodec, span int) []longPassage {
	books := readLongManifest(moreRoot + "catalog.json")
	authors := map[string]bool{}
	for _, b := range readLongManifest(originalRoot + "manifest.json") {
		authors[b.Author] = true
	}
	for _, b := range books {
		if b.Split == "train" {
			authors[b.Author] = true
		}
	}
	var candidates []longPassage
	seek := map[[17]rune][]int{}
	for _, b := range books {
		if b.Split != "holdout" {
			continue
		}
		if authors[b.Author] {
			panic("holdout overlaps author")
		}
		r := readLongText(moreRoot, b.ID)
		for j := 0; j+span <= len(r) && j < span*30; j += span {
			k := len(candidates)
			for a := j; a+17 <= j+span; a++ {
				key := [17]rune(r[a : a+17])
				seek[key] = append(seek[key], k)
			}
			candidates = append(candidates, longPassage{b.ID, b.Author, c.encode(string(r[j : j+span]))[:span]})
		}
	}
	bad := map[int]bool{}
	scan := func(r []rune) {
		for j := 0; j+17 <= len(r); j++ {
			for _, k := range seek[[17]rune(r[j:j+17])] {
				bad[k] = true
			}
		}
	}
	for _, b := range readLongManifest(originalRoot + "manifest.json") {
		scan(readLongText(originalRoot+"books/", b.ID))
	}
	for _, b := range books {
		if b.Split == "train" {
			scan(readLongText(moreRoot, b.ID))
		}
	}
	counts := map[string]int{}
	var out []longPassage
	for i, p := range candidates {
		if bad[i] || counts[p.group] >= 8 {
			continue
		}
		counts[p.group]++
		out = append(out, p)
	}
	fmt.Println("reserved", len(counts), "authors", len(candidates), "candidates", len(bad), "overlap", len(out), "selected")
	if len(counts) < 6 || len(out) < 32 {
		panic("insufficient independent data")
	}
	return out
}

type windowScore struct {
	bits       float64
	hit, count int
}
type pieceScore struct {
	row, from, start int
	tokens           []symbol
}

func evalWindows(g *metalDevice, m *model, c pixelCodec, samples []longPassage, n, overlap int) ([][4]windowScore, [4]windowScore) {
	if n <= overlap || n > 512 || overlap < 0 || (n-overlap)%2 != 0 {
		panic("invalid window")
	}
	var pieces []pieceScore
	targets := len(samples[0].seq) - 1
	if targets != 512 && targets != 1024 {
		panic("unexpected evaluation length")
	}
	for j, s := range samples {
		if len(s.seq) != targets+1 {
			panic("mixed evaluation lengths")
		}
		for start := 0; start < targets; {
			from := 0
			if start > 0 {
				from = overlap
			}
			end := min(targets, start+n-from)
			pieces = append(pieces, pieceScore{j, from, start, s.seq[start-from : end+1]})
			start = end
		}
	}
	rows := make([][4]windowScore, len(samples))
	var sums [4]windowScore
	size := max(1, 256/n)
	for i := 0; i < len(pieces); i += size {
		batch := make([][]symbol, size)
		for j := range batch {
			batch[j] = pieces[min(len(pieces)-1, i+j)].tokens
		}
		// The last piece can be shorter than n. Use the actual row stride.
		_, e := g.pixelBatch(m, c, batch, false)
		mustWiki(e)
		for j := 0; j < size && i+j < len(pieces); j++ {
			p := pieces[i+j]
			for k := p.from; k < len(p.tokens)-1; k++ {
				bin := (p.start + k - p.from) / (targets / 4)
				off := j*g.length + k
				for _, s := range []*windowScore{&rows[p.row][bin], &sums[bin]} {
					s.bits += float64(g.mem[g.losses+off]) / math.Ln2
					s.hit += int(g.mem[g.hits+off])
					s.count++
				}
			}
		}
	}
	for _, v := range rows {
		for _, s := range v {
			if s.count != targets/4 {
				panic("missing or duplicated token")
			}
		}
	}
	return rows, sums
}

func TestLongEval(t *testing.T) {
	specs := os.Getenv("LONG_EVAL")
	if specs == "" {
		t.Skip("LONG_EVAL required")
	}
	t.Chdir("../..")
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	_, c, e := loadPixel(nightBase + "-4096")
	mustWiki(e)
	samples := longDevelopment(c)
	if os.Getenv("LONG_FINAL") == "1" {
		samples = longUnseen(c, 513)
	} else if os.Getenv("LONG_FINAL") == "1024" {
		samples = longUnseen(c, 1025)
	}
	for _, spec := range strings.Split(specs, ",") {
		parts := strings.Split(spec, ":")
		if len(parts) != 4 {
			t.Fatal("expected output:model:window:overlap")
		}
		name, key := parts[0], parts[1]
		if name != filepath.Base(name) {
			t.Fatal("invalid output")
		}
		n, e := strconv.Atoi(parts[2])
		mustWiki(e)
		overlap, e := strconv.Atoi(parts[3])
		mustWiki(e)
		m, codec, e := loadPixel(key)
		mustWiki(e)
		if codec.Alphabet != c.Alphabet {
			t.Fatal("vocabulary mismatch")
		}
		if os.Getenv("LONG_PREFIX") == "1" && n >= 256 && len(samples[0].seq) == 513 {
			longPrefix(g, m, c, samples, n, name)
		}
		rows, sums := evalWindows(g, m, c, samples, n, overlap)
		var csv strings.Builder
		fmt.Fprintln(&csv, "book,passage,quarter,total_bits,hits,tokens")
		for i, row := range rows {
			for j, s := range row {
				fmt.Fprintf(&csv, "%s,%d,%d,%.8f,%d,%d\n", samples[i].book, i, j+1, s.bits, s.hit, s.count)
			}
		}
		fmt.Print(name)
		for _, s := range sums {
			fmt.Printf(" %.4f/%.2f", s.bits/float64(s.count), 100*float64(s.hit)/float64(s.count))
		}
		fmt.Println()
		mustWiki(os.WriteFile(nightRoot+name+".csv", []byte(csv.String()), 0644))
	}
}

// Keep the last 128 inputs. Score only the last 64 targets so that a
// splice cannot alter the immediately preceding 64 tokens.
func longPrefix(g *metalDevice, m *model, c pixelCodec, samples []longPassage, n int, name string) {
	if n != 256 && n != 512 {
		panic("prefix comparison needs 256 or 512 positions")
	}
	var csv strings.Builder
	fmt.Fprintln(&csv, "book,passage,donor,original_bits,other_bits,short_bits,tokens")
	var sums [3]float64
	for i, p := range samples {
		donor := (i + len(samples)/2) % len(samples)
		for k := 0; k < len(samples) && samples[donor].group == p.group; k++ {
			donor = (donor + 1) % len(samples)
		}
		if samples[donor].group == p.group {
			panic("no distinct author")
		}
		full := p.seq[512-n:]
		short := full[n-128:]
		other := append([]symbol(nil), samples[donor].seq[512-n:384]...)
		other = append(other, short...)
		fmt.Fprintf(&csv, "%s,%d,%s", p.book, i, samples[donor].book)
		for mode, input := range [][]symbol{full, other, short} {
			r, e := g.pixelBatch(m, c, [][]symbol{input}, false)
			mustWiki(e)
			if r.n != len(input)-1 {
				panic("bad length")
			}
			var bits float64
			for j := r.n - 64; j < r.n; j++ {
				bits += float64(g.mem[g.losses+j]) / math.Ln2
			}
			sums[mode] += bits
			fmt.Fprintf(&csv, ",%.8f", bits)
		}
		fmt.Fprintln(&csv, ",64")
	}
	fmt.Print(name, " prefix bits: true/other/short")
	for _, s := range sums {
		fmt.Printf(" %.5f", s/float64(len(samples)*64))
	}
	fmt.Println()
	mustWiki(os.WriteFile(nightRoot+name+"-prefix.csv", []byte(csv.String()), 0644))
}

func TestReplayOptions(t *testing.T) {
	specs := os.Getenv("LONG_REPLAY")
	if specs == "" {
		t.Skip("LONG_REPLAY required")
	}
	t.Chdir("../..")
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	_, c, e := loadPixel(nightBase + "-4096")
	mustWiki(e)
	var samples [][]symbol
	for _, b := range readLongManifest(originalRoot + "manifest.json") {
		if b.Split != "test" {
			continue
		}
		r := readLongText(originalRoot+"books/", b.ID)
		for j := range 6 {
			start := j * (len(r) - 1025) / 6
			samples = append(samples, c.encode(string(r[start : start+1025]))[:1025])
		}
	}
	if len(samples) != 30 {
		t.Fatal(len(samples))
	}
	for _, spec := range strings.Split(specs, ",") {
		parts := strings.Split(spec, ":")
		if len(parts) != 3 || filepath.Base(parts[0]) != parts[0] {
			t.Fatal(spec)
		}
		n, e := strconv.Atoi(parts[2])
		mustWiki(e)
		if n != 256 && n != 512 {
			t.Fatal(n)
		}
		m, codec, e := loadPixel(parts[1])
		mustWiki(e)
		if c.Alphabet != codec.Alphabet {
			t.Fatal("vocabulary mismatch")
		}
		var csv strings.Builder
		fmt.Fprintln(&csv, "model,window,overlap,prefix,extra_inputs,late_bits,late_accuracy_pct")
		for _, overlap := range []int{n / 8, n / 4, n / 2} {
			for _, keep := range []int{0, 16} {
				var score windowScore
				extra := 0
				for start := 0; start < 1024; {
					from := 0
					if start > 0 {
						from = overlap
					}
					end := min(1024, start+n-from)
					extra += from
					if end > 512 {
						for _, s := range samples {
							seq := s[start-from : end+1]
							if from > 0 && keep > 0 {
								seq = append([]symbol(nil), seq...)
								copy(seq[:keep], s[:keep])
							}
							r, e := g.pixelBatch(m, c, [][]symbol{seq}, false)
							mustWiki(e)
							if r.n != end-start+from {
								t.Fatal("unexpected length")
							}
							for k := max(512, start); k < end; k++ {
								off := k - start + from
								score.bits += float64(g.mem[g.losses+off]) / math.Ln2
								score.hit += int(g.mem[g.hits+off])
								score.count++
							}
						}
					}
					start = end
				}
				if score.count != len(samples)*512 {
					t.Fatal("target count")
				}
				row := fmt.Sprintf("%s,%d,%d,%d,%d,%.6f,%.5f\n", parts[0], n, overlap, keep, extra, score.bits/float64(score.count), 100*float64(score.hit)/float64(score.count))
				fmt.Print(row)
				csv.WriteString(row)
			}
		}
		mustWiki(os.WriteFile(nightRoot+parts[0]+"-replay.csv", []byte(csv.String()), 0644))
	}
}

// Cross-score the generated continuation, excluding the original prompt.
// The reference shares training data with the generators.
func TestLongCrossScore(t *testing.T) {
	names := os.Getenv("LONG_CROSS")
	if names == "" {
		t.Skip("LONG_CROSS required")
	}
	t.Chdir("../..")
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	m, c, e := loadPixel(nightRoot + "mixed256/65536")
	mustWiki(e)
	var csv strings.Builder
	fmt.Fprintln(&csv, "version,prompt_index,reference_bits,generated_tokens")
	re := regexp.MustCompile(`(?m)pixel_sequence_test.go:[0-9]+: ([0-9]+) in=([0-9]+) out=([0-9]+) (.+)$`)
	for _, name := range strings.Split(names, ",") {
		if filepath.Base(name) != name {
			t.Fatal(name)
		}
		raw, e := os.ReadFile(nightRoot + name + "/qemu.log")
		mustWiki(e)
		lines := re.FindAllStringSubmatch(string(raw), -1)
		if len(lines) == 0 || !strings.Contains(string(raw), "--- PASS: TestPixelSequence") {
			t.Fatal("incomplete", name)
		}
		var total float64
		var count int
		for _, r := range lines {
			prompt, e := strconv.Atoi(r[2])
			mustWiki(e)
			out, e := strconv.Atoi(r[3])
			mustWiki(e)
			seq := c.encode(r[4])
			if len(seq) != prompt+out {
				t.Fatal("token mismatch", name, len(seq), prompt, out)
			}
			var bits float64
			n := 0
			for start := 0; start < len(seq)-1; {
				from := max(0, start-32)
				end := min(len(seq)-1, from+256)
				v, e := g.pixelContext(m, c, [][]symbol{seq[from : end+1]}, []int{max(prompt, start+1) - from}, false)
				mustWiki(e)
				bits += v.loss / math.Ln2
				n += v.n
				start = end
			}
			if n != out {
				t.Fatal(n, out)
			}
			total += bits
			count += n
			fmt.Fprintf(&csv, "%s,%s,%.6f,%d\n", name, r[1], bits, n)
		}
		fmt.Printf("%s %.5f\n", name, total/float64(count))
	}
	mustWiki(os.WriteFile(nightRoot+"cross.csv", []byte(csv.String()), 0644))
}
