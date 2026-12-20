//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Stage 2 continues from a common checkpoint. Use the original 97
// works alone (repeat), or shuffle the new works into the same stream.
func novelCorpus(t *testing.T, c pixelCodec, mixed bool) ([][]symbol, [][]symbol, [32]byte, [32]byte) {
	train, dev, base := nightCorpus(t, c)
	if !mixed {
		return train, dev, base, base
	}
	sum := sha256.New()
	sum.Write(base[:])
	seen, unseen := map[string]bool{}, map[string]bool{}
	for _, b := range readLongManifest(originalRoot + "manifest.json") {
		seen[b.ID] = true
	}
	books := readLongManifest(moreRoot + "catalog.json")
	for _, b := range books {
		if b.Split == "holdout" {
			unseen[b.Author] = true
		}
	}
	num, chars := 0, 0
	for _, b := range books {
		if b.Split == "holdout" {
			continue
		}
		if b.Split != "train" || unseen[b.Author] || seen[b.ID] {
			t.Fatal("invalid training source", b.ID)
		}
		seen[b.ID] = true
		r := readLongText(moreRoot, b.ID)
		if len(r) != b.Chars {
			t.Fatal("length changed", b.ID)
		}
		fmt.Fprintln(sum, b.ID, string(r))
		train = append(train, c.encode(string(r)))
		num++
		chars += len(r)
	}
	fmt.Println("extra works", num, chars)
	if num != 360 || chars != 8010804 {
		t.Fatal("archive selection changed")
	}
	var fp [32]byte
	copy(fp[:], sum.Sum(nil))
	return train, dev, base, fp
}

func originFingerprint(n int, hash [32]byte) [32]byte {
	if n == 256 {
		return sha256.Sum256([]byte(fmt.Sprint("long-ja-1-128-then-256", hash)))
	}
	return sha256.Sum256([]byte(fmt.Sprint("long-ja-1", n, hash)))
}
func novelFingerprint(n int, group string, hash [32]byte) [32]byte {
	return sha256.Sum256([]byte(fmt.Sprint("novel-1", group, n, hash)))
}

func checkNovelState(t *testing.T, opt *optimizer, path string, fp [32]byte, age int) {
	mustWiki(opt.state(path+".state", fp, true))
	if opt.step != age {
		t.Fatalf("bad step %d vs %d", opt.step, age)
	}
	old, _, e := loadPixel(path)
	mustWiki(e)
	for k, v := range old.w {
		if !slices.Equal(v.x, opt.m.w[k].x) {
			t.Fatal("weight mismatch", path, k)
		}
	}
}
func TestNovelFit(t *testing.T) {
	group := os.Getenv("NOVEL_GROUP")
	if group == "" {
		t.Skip("NOVEL_GROUP required")
	}
	cool := group == "cool"
	wide := group == "wide" || cool
	if group != "repeat" && group != "mixed" && !wide {
		t.Fatal(group)
	}
	t.Chdir("../..")
	n, e := strconv.Atoi(os.Getenv("LONG_JA"))
	mustWiki(e)
	if (!wide && n != 128 && n != 256) || (wide && n != 256 && n != 512) {
		t.Fatal(n)
	}
	target, e := strconv.Atoi(os.Getenv("LONG_STEPS"))
	mustWiki(e)
	width, limit, epoch := 256, 65536, 100
	path := nightRoot + "n" + strconv.Itoa(n) + "/32768"
	if wide {
		width, limit, epoch = 512, 12288, 200
		path = nightRoot + "mixed256/65536"
	}
	if cool {
		if n != 256 {
			t.Fatal(n)
		}
		limit = 20480
		path = nightRoot + "wide256/12288"
	}
	if target < 1 || target > limit {
		t.Fatal(target)
	}
	prefix := fmt.Sprintf("%s%s%d/", nightRoot, group, n)
	mustWiki(os.MkdirAll(prefix, 0755))
	m, c, e := loadPixel(path)
	mustWiki(e)
	meta, e := os.ReadFile(path + ".json")
	mustWiki(e)
	train, dev, parent, hash := novelCorpus(t, c, group != "repeat")
	fp := novelFingerprint(n, group, hash)
	opt := newOptimizer(m)
	base := 4096 + 32768
	startFP := originFingerprint(n, parent)
	var passages []longPassage
	if wide {
		startFP = novelFingerprint(256, "mixed", hash)
		base += 65536
		passages = longDevelopment(c)
	}
	if cool {
		base += 12288
		startFP = novelFingerprint(256, "wide", hash)
	}
	if _, e = os.Stat(prefix + "resume.state"); e == nil {
		mustWiki(opt.state(prefix+"resume.state", fp, true))
	} else if os.IsNotExist(e) {
		checkNovelState(t, opt, path, startFP, base)
	} else {
		t.Fatal(e)
	}
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	offset := opt.step - base
	if cool {
		offset += 12288
	}
	data := blockEpoch(train, epoch, width)
	fmt.Println("start", group, n, "resume", offset, "epoch size", len(data), "dev", len(dev), time.Now())
	for offset >= len(data) {
		offset -= len(data)
		epoch++
		data = blockEpoch(train, epoch, width)
	}
	var loss float64
	var seen int
	save := func(step int, seconds float64) {
		var b, a, l, h float64
		if wide {
			_, sums := evalWindows(g, m, c, passages, n, n/8)
			for _, v := range sums {
				b += v.bits / float64(4*v.count)
				a += 100 * float64(v.hit) / float64(4*v.count)
			}
			l = sums[3].bits / float64(sums[3].count)
			h = 100 * float64(sums[3].hit) / float64(sums[3].count)
		} else {
			b, a, l, h = nightMetrics(g, m, c, dev, n)
		}
		key := fmt.Sprintf("%s%05d", prefix, step)
		row := fmt.Sprintf("%s,%d,%d,%.6f,%.6f,%.5f,%.6f,%.5f,%.3f,%d\n", group, n, step, loss/math.Ln2/float64(max(1, seen)), b, a, l, h, seconds, seen)
		if step%1024 == 0 || step == target {
			mustWiki(os.WriteFile(key+".json", meta, 0644))
			mustWiki(m.export(key + ".safetensors"))
		}
		if step%8192 == 0 || step == target {
			mustWiki(opt.state(key+".state", fp, false))
		}
		mustWiki(os.WriteFile(key+".csv", []byte(row), 0644))
		mustWiki(opt.state(prefix+"resume.state", fp, false))
		fmt.Print(row)
		loss = 0
		seen = 0
	}
	if opt.step == base {
		save(0, 0)
	}
	start := time.Now()
	for opt.step < base+target {
		if offset == len(data) {
			epoch++
			data = blockEpoch(train, epoch, width)
			offset = 0
		}
		seq := nightSplit(data[offset], n)
		offset++
		r, e := g.pixelBatch(m, c, seq, true)
		mustWiki(e)
		if r.n != width {
			t.Fatal(r.n)
		}
		step := opt.step - base + 1
		lr := .00005 + .000225*(1+math.Cos(math.Pi*float64(step-256)/float64(limit-256)))
		if step <= 256 {
			lr = .0001 + .0004*float64(step)/256
		}
		if wide {
			lr *= 0.5
		}
		if cool {
			lr *= 0.5
		}
		mustWiki(opt.update(r.n, opt.step, lr, true))
		seen += r.n
		loss += r.loss
		if step == 32 || step%512 == 0 || step == target {
			save(step, time.Since(start).Seconds())
			start = time.Now()
		}
	}
}

// Freeze the ordered archive list for reproducibility. Do not publish texts.
func TestNovelIndex(t *testing.T) {
	if os.Getenv("LONG_INDEX") == "" {
		t.Skip("LONG_INDEX required")
	}
	t.Chdir("../..")
	_, c, e := loadPixel(nightBase + "-4096")
	mustWiki(e)
	train, _, base, h := novelCorpus(t, c, true)
	fmt.Printf("input %x extended %x: %d blocks\n", base, h, len(nightEpoch(train, 100)))
	var csv strings.Builder
	fmt.Fprintln(&csv, "id,split,chars,zip_sha256")
	for _, b := range readLongManifest(moreRoot + "catalog.json") {
		fmt.Fprintf(&csv, "%s,%s,%d,%s\n", b.ID, b.Split, b.Chars, b.SHA256)
	}
	mustWiki(os.WriteFile(nightRoot+"archive.csv", []byte(csv.String()), 0644))
}
