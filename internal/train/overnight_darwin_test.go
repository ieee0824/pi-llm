//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const nightRoot = "build/long-ja/"
const nightBase = repDir + "8k2-A-42"

func nightCorpus(t *testing.T, c pixelCodec) ([][]symbol, [][]symbol, [32]byte) {
	const root = "build/prepare/hundred/"
	var books []struct {
		ID, Split   string
		Start, Used int
	}
	data, e := os.ReadFile(root + "manifest.json")
	mustWiki(e)
	mustWiki(json.Unmarshal(data, &books))
	var train, dev [][]symbol
	sum := sha256.New()
	sum.Write([]byte(c.Alphabet))
	for _, b := range books {
		if !validBookID(b.ID) {
			t.Fatal("bad ID")
		}
		buf, e := os.ReadFile(root + "books/" + b.ID + ".txt")
		mustWiki(e)
		text := []rune(strings.ReplaceAll(string(buf), "\n", ""))
		if b.Split == "train" {
			text = text[b.Start : b.Start+b.Used]
		}
		fmt.Fprintln(sum, b.ID, b.Split, string(text))
		tokens := c.encode(string(text))
		if b.Split == "train" {
			if len(tokens) > 256 {
				train = append(train, tokens)
			}
		} else if b.Split == "test" {
			for i := range 12 {
				start := i * (len(tokens) - 257) / 12
				dev = append(dev, tokens[start:start+257])
			}
		} else {
			t.Fatal("bad split")
		}
	}
	if len(dev) != 60 || len(train) == 0 {
		t.Fatal("missing corpus")
	}
	var fp [32]byte
	copy(fp[:], sum.Sum(nil))
	return train, dev, fp
}

// One pass covers every full block in a work. Shift the origin on
// subsequent passes and shuffle globally, preserving contiguous targets.
func nightEpoch(train [][]symbol, epoch int) [][]symbol {
	return blockEpoch(train, epoch, 256)
}
func blockEpoch(train [][]symbol, epoch, width int) [][]symbol {
	var out [][]symbol
	rng := rand.New(rand.NewPCG(20261220, uint64(500+epoch)))
	for _, book := range train {
		if len(book) <= width {
			continue
		}
		start := rng.IntN(min(width, len(book)-width))
		for i := start; i+width < len(book); i += width {
			out = append(out, book[i:i+width+1])
		}
	}
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
func nightSplit(x []symbol, n int) [][]symbol {
	var out [][]symbol
	for i := 0; i+n < len(x); i += n {
		out = append(out, x[i:i+n+1])
	}
	return out
}
func nightMetrics(g *metalDevice, m *model, c pixelCodec, dev [][]symbol, n int) (bits, hit, late, lateHit float64) {
	for _, x := range dev {
		r, e := g.pixelBatch(m, c, nightSplit(x, n), false)
		mustWiki(e)
		bits += r.loss
		hit += float64(r.hits)
		for j := range 256 {
			if j%n >= n/2 {
				late += float64(g.mem[g.losses+j])
				lateHit += float64(g.mem[g.hits+j])
			}
		}
	}
	size := float64(len(dev) * 256)
	return bits / size / math.Ln2, hit * 100 / size, late * 2 / size / math.Ln2, lateHit * 200 / size
}

func nightResume(t *testing.T, opt *optimizer, c pixelCodec) {
	var test, extra []string
	alpha, train, dev, e := pixelWindowsExtra(&test, 6, 1024, &extra)
	mustWiki(e)
	if c.Alphabet != alpha {
		t.Fatal("wrong dictionary")
	}
	base, _ := diversityStream(42, train, extra)
	stream := repStream(base, 42, "8k2")
	fp := sha256.Sum256([]byte(fmt.Sprint(reModels[0], 42, alpha, stream, dev, "8k2", "repetition-v1")))
	mustWiki(opt.state(nightBase+".state", fp, true))
	if opt.step != 4096 {
		t.Fatal(opt.step)
	}
	old, _, e := loadPixel(nightBase + "-4096")
	mustWiki(e)
	for k, v := range old.w {
		if !slices.Equal(v.x, opt.m.w[k].x) {
			t.Fatal("resume mismatch", k)
		}
	}
}

func TestNightFit(t *testing.T) {
	if os.Getenv("LONG_JA") == "" {
		t.Skip("LONG_JA required")
	}
	t.Chdir("../..")
	n, e := strconv.Atoi(os.Getenv("LONG_JA"))
	mustWiki(e)
	if n != 16 && n != 64 && n != 128 && n != 256 {
		t.Fatal(n)
	}
	target, e := strconv.Atoi(os.Getenv("LONG_STEPS"))
	mustWiki(e)
	if target < 1 || target > 32768 {
		t.Fatal(target)
	}
	prefix := fmt.Sprintf("%sn%d/", nightRoot, n)
	mustWiki(os.MkdirAll(prefix, 0755))
	m, c, e := loadPixel(nightBase + "-4096")
	mustWiki(e)
	meta, e := os.ReadFile(nightBase + "-4096.json")
	mustWiki(e)
	train, dev, hash := nightCorpus(t, c)
	fp := sha256.Sum256([]byte(fmt.Sprint("long-ja-1", n, hash)))
	// The 256-position arm branches from exactly the same 16,384-update
	// optimizer as the 128-position continuation, including Adam moments.
	if n == 256 {
		if target <= 16384 {
			t.Fatal("256-position continuation requires >16384 updates")
		}
		fp = sha256.Sum256([]byte(fmt.Sprint("long-ja-1-128-then-256", hash)))
	}
	opt := newOptimizer(m)
	if _, e := os.Stat(prefix + "resume.state"); e == nil {
		mustWiki(opt.state(prefix+"resume.state", fp, true))
	} else if os.IsNotExist(e) && n == 256 {
		start := sha256.Sum256([]byte(fmt.Sprint("long-ja-1", 128, hash)))
		mustWiki(opt.state(nightRoot+"n128/16384.state", start, true))
		if opt.step != 4096+16384 {
			t.Fatal("wrong 128 branch point", opt.step)
		}
	} else if os.IsNotExist(e) {
		nightResume(t, opt, c)
	} else {
		t.Fatal(e)
	}
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	offset := opt.step - 4096
	epoch := 0
	data := nightEpoch(train, epoch)
	fmt.Println("start", n, "resume", offset, "epoch size", len(data), "dev", len(dev), time.Now())
	for offset >= len(data) {
		offset -= len(data)
		epoch++
		data = nightEpoch(train, epoch)
	}
	var loss float64
	var seen int
	save := func(step int, seconds float64) {
		b, a, l, h := nightMetrics(g, m, c, dev, n)
		key := fmt.Sprintf("%s%05d", prefix, step)
		row := fmt.Sprintf("%d,%d,%.6f,%.6f,%.5f,%.6f,%.5f,%.3f,%d\n", n, step, loss/math.Ln2/float64(max(1, seen)), b, a, l, h, seconds, seen)
		if step%1024 == 0 || step == target {
			mustWiki(os.WriteFile(key+".json", meta, 0644))
			mustWiki(m.export(key + ".safetensors"))
		}
		mustWiki(os.WriteFile(key+".csv", []byte(row), 0644))
		if step == 16384 || step == 32768 {
			mustWiki(opt.state(key+".state", fp, false))
		}
		mustWiki(opt.state(prefix+"resume.state", fp, false))
		fmt.Print(row)
		loss = 0
		seen = 0
	}
	if opt.step == 4096 || (n == 256 && opt.step == 4096+16384) {
		save(opt.step-4096, 0)
	}
	start := time.Now()
	for opt.step < 4096+target {
		if offset == len(data) {
			epoch++
			data = nightEpoch(train, epoch)
			offset = 0
		}
		seq := nightSplit(data[offset], n)
		offset++
		r, e := g.pixelBatch(m, c, seq, true)
		mustWiki(e)
		if r.n != 256 {
			t.Fatal(r.n)
		}
		step := opt.step - 4096 + 1
		lr := (.0001 + .00035*(1+math.Cos(math.Pi*float64(step)/32768))) * min(1, float64(step)/128)
		mustWiki(opt.update(r.n, opt.step, lr, true))
		seen += r.n
		loss += r.loss
		if step == 32 || step%512 == 0 || step == target {
			save(step, time.Since(start).Seconds())
			start = time.Now()
		}
	}
}
