// Command qwenpack builds fixed-shape QW41 images and runs the Mac-only
// dense reference comparison. No model code is downloaded or executed.
package main

import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

var scale = flag.String("size", "0.5b", "Qwen2.5-Coder-Instruct profile: 0.5b, 1.5b or 3b")
var source = flag.String("src", "", "verified snapshot (default build/asm-comparison/qwen-SIZE)")
var dest = flag.String("out", "", "output directory (default build/qwen or build/nuc/qwen-SIZE)")
var variant = flag.String("variant", "compare", "fetch, compare, refine, A, B, C, ref, original, or assets")
var length = flag.Int("length", 16, "maximum number of predictions in reference mode")
var image = flag.String("model", "", "packed image for ref or assets mode")
var known = flag.String("prompts", "", "JSON file with prompts")

func check(e error) {
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func path(s string) string { return filepath.Join(*dest, s) }
func write(name string, data []byte) {
	p := path(name)
	check(os.WriteFile(p+".tmp", data, 0644))
	check(os.Rename(p+".tmp", p))
}
func save(name string, value any) {
	b, e := json.MarshalIndent(value, "", "  ")
	check(e)
	write(name, append(b, '\n'))
}

type metric struct {
	N, Match int
	KL, NLL  float64
}

func (a *metric) add(b metric) {
	a.N += b.N
	a.Match += b.Match
	a.KL += b.KL
	a.NLL += b.NLL
}
func (a metric) mean() metric { a.KL /= float64(a.N); a.NLL /= float64(a.N); return a }

type score struct {
	ByQuestion []metric
	Total      metric
}
type target struct {
	input, answer []int
	logits        []float32
}

func examples(t *q.Tokenizer, m q.Model, ex []example, imp q.Importance) []target {
	return examplesFor(q.Coder05, t, m, ex, imp)
}

func examplesFor(profile q.Profile, t *q.Tokenizer, m q.Model, ex []example, imp q.Importance) []target {
	var set []target
	for _, p := range ex {
		answer := append(t.Encode(p.Answer), 151645)
		input := append(t.Prompt(p.Question), answer[:len(answer)-1]...)
		ref := reference{profile: profile, m: m, imp: imp}
		logits := ref.forward(input, len(answer))
		if imp == nil {
			set = append(set, target{input, answer, logits})
		}
	}
	return set
}
func logsum(x []float32, peak int) float64 {
	var z float64
	for _, v := range x {
		z += math.Exp(float64(v) - float64(x[peak]))
	}
	return math.Log(z) + float64(x[peak])
}
func compare(a, b []float32, tok int) metric {
	x, _ := top(a)
	y, _ := top(b)
	p := logsum(a, x)
	s := logsum(b, y)
	v := metric{N: 1, NLL: s - float64(b[tok])}
	if x == y {
		v.Match++
	}
	for j, k := range a {
		lp := float64(k) - p
		v.KL += math.Exp(lp) * (lp - (float64(b[j]) - s))
	}
	if math.IsNaN(v.KL) || math.IsInf(v.KL, 0) {
		panic("non-finite logits")
	}
	return v
}
func evaluate(name string, m q.Model, set []target) score {
	var result score
	for _, p := range set {
		var question metric
		z := p.logits
		if m != nil {
			r := reference{m: m}
			z = r.forward(p.input, len(p.answer))
		}
		for i, y := range p.answer {
			question.add(compare(p.logits[i*q.V:(i+1)*q.V], z[i*q.V:(i+1)*q.V], y))
		}
		result.ByQuestion = append(result.ByQuestion, question.mean())
		result.Total.add(question)
	}
	result.Total = result.Total.mean()
	v := result.Total
	fmt.Printf("%s: KL %.6f NLL %.6f top1 %d/%d\n", name, v.KL, v.NLL, v.Match, v.N)
	return result
}

type result struct {
	Name       string
	RelativeL2 float64
	Selection  score
}

func distortion(orig, m q.Model) float64 {
	var den, num float64
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		b := m[t.Key]
		for i, v := range orig[t.Key] {
			x := float64(v)
			e := float64(b[i]) - x
			den += x * x
			num += e * e
		}
	}
	return math.Sqrt(num / den)
}
func assets(profile q.Profile, t *q.Tokenizer, b []byte, name string) {
	if len(b) != profile.Size() || string(b[:q.Header]) != string(profile.ArchiveHeader()) {
		check(fmt.Errorf("invalid QW41 archive"))
	}
	check(t.Tables(path("assets")))
	width := profile.Dimensions().H
	var rope []byte
	for i := 0; i < q.CTX; i++ {
		for j := 0; j < width/2; j++ {
			s, c := math.Sincos(float64(i) * math.Pow(1e6, -float64(2*j)/float64(width)))
			rope = q.LE.AppendUint32(rope, math.Float32bits(float32(c)))
			rope = q.LE.AppendUint32(rope, math.Float32bits(float32(s)))
		}
	}
	write("assets/rope.bin", rope)
	write("boot/model.sfm", b)
	crc := crc32.ChecksumIEEE(b)
	fmt.Printf("QW41 variant=%s model_bytes=%d crc=%08x sha256=%x\n", name, len(b), crc, sha256.Sum256(b))
	rs := fmt.Sprintf("pub const MODEL_LEN:usize=%d;\npub const MODEL_CRC:u32=0x%08x;\npub const CTX:usize=%d;\npub const BATCH:usize=16;\n", len(b), crc, q.CTX)
	write("assets/index.rs", []byte(rs))
}

type prediction struct {
	ID, Runner    int
	Logit, Second float32
}
type answer struct {
	Prompt   string
	InputIDs []int
	Tokens   []prediction
	Text     string
	EOS      bool
}

func generate(profile q.Profile, t *q.Tokenizer, m q.Model) {
	if *length < 1 || *length > q.CTX {
		check(fmt.Errorf("invalid length"))
	}
	prompts := flag.Args()
	if *known != "" {
		b, e := os.ReadFile(*known)
		check(e)
		check(json.Unmarshal(b, &prompts))
	}
	for _, question := range prompts {
		r := reference{profile: profile, m: m}
		ids := t.Prompt(question)
		a := answer{Prompt: question, InputIDs: ids}
		if len(ids)+*length > q.CTX {
			check(fmt.Errorf("context overflow"))
		}
		var out []int
		for i := 0; i < *length; i++ {
			z := r.forward(ids, 1)
			x, y := top(z)
			a.Tokens = append(a.Tokens, prediction{x, y, z[x], z[y]})
			if t.IsEOS(x) {
				a.EOS = true
				break
			}
			out = append(out, x)
			ids = []int{x}
		}
		a.Text = t.Decode(out)
		check(json.NewEncoder(os.Stdout).Encode(a))
	}
}
func main() {
	flag.Parse()
	profile := q.Coder05
	defaultDest := "build/qwen"
	switch *scale {
	case "0.5b":
	case "1.5b", "3b":
		profile = q.Coder15
		if *scale == "3b" {
			profile = q.Coder3
		}
		defaultDest = "build/nuc/qwen-" + *scale
		switch *variant {
		case "fetch", "C", "original", "ref", "assets":
		default:
			check(fmt.Errorf("%s supports -variant fetch, C, original, ref or assets", *scale))
		}
	default:
		check(fmt.Errorf("unsupported Qwen size %q", *scale))
	}
	if *source == "" {
		*source = "build/asm-comparison/qwen-" + *scale
	}
	if *dest == "" {
		*dest = defaultDest
	}
	if *variant == "fetch" {
		check(fetch(profile, *source))
		return
	}
	seen := map[string]bool{}
	for _, part := range [][]example{calibrate, choose, confirm, moreCode, recheck} {
		for _, p := range part {
			if seen[p.Question] {
				panic("duplicate prompt")
			}
			seen[p.Question] = true
		}
	}
	t, e := q.OpenTokenizer(*source)
	check(e)
	if *image == "" {
		*image = path("boot/model.sfm")
	}
	if *variant == "ref" || *variant == "assets" {
		b, e := os.ReadFile(*image)
		check(e)
		if *variant == "ref" {
			m, e := profile.Expand(b)
			check(e)
			generate(profile, t, m)
			return
		}
		check(os.MkdirAll(path("boot"), 0755))
		check(os.MkdirAll(path("assets"), 0755))
		assets(profile, t, b, *image)
		return
	}
	m, e := profile.Original(*source)
	check(e)
	if *variant == "refine" {
		*dest = path("refinement")
		check(os.MkdirAll(*dest, 0755))
		refine(t, m)
		return
	}
	if *variant == "original" {
		generate(profile, t, m)
		return
	}
	check(os.MkdirAll(path("boot"), 0755))
	check(os.MkdirAll(path("assets"), 0755))
	imp := q.Importance{}
	if *variant == "C" || *variant == "compare" {
		examplesFor(profile, t, m, calibrate, imp)
	}
	if *variant != "compare" {
		b, e := profile.Pack(m, *variant, imp)
		check(e)
		assets(profile, t, b, *variant)
		return
	}
	selected := examples(t, m, choose, nil)
	report := struct {
		Variants []result
		Winner   string
		Holdout  map[string]score
	}{}
	report.Variants = append(report.Variants, result{"BF16", 0, evaluate("BF16", nil, selected)})
	minKL := math.Inf(1)
	for _, name := range []string{"A", "B", "C"} {
		runtime.GC()
		now := time.Now()
		b, e := q.Pack(m, name, imp)
		check(e)
		write(name+".sfm", b)
		fmt.Printf("variant=%s elapsed=%s crc=%08x\n", name, time.Since(now), crc32.ChecksumIEEE(b))
		test, e := q.Expand(b)
		check(e)
		v := result{name, distortion(m, test), evaluate(name, test, selected)}
		report.Variants = append(report.Variants, v)
		if v.Selection.Total.KL < minKL {
			minKL = v.Selection.Total.KL
			report.Winner = name
		}
	}
	fmt.Println("selection fixed:", report.Winner)
	save("selection.json", report)
	held := examples(t, m, confirm, nil)
	b, e := os.ReadFile(path(report.Winner + ".sfm"))
	check(e)
	test, e := q.Expand(b)
	check(e)
	report.Holdout = map[string]score{"BF16": evaluate("holdout BF16", nil, held), report.Winner: evaluate("holdout "+report.Winner, test, held)}
	save("comparison.json", report)
	assets(profile, t, b, report.Winner)
}
