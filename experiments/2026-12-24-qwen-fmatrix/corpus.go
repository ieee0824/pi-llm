//go:build qwf

package main

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const evaluationCommit = "5612de581b372482b19626b2ba95f7c140ef33a3"
const before, after = 96, 128

type excerpt struct {
	Category, File, WindowSHA string
	StartToken                int
	ids                       []int
}

func gitData(args ...string) []byte {
	b, err := exec.Command("git", args...).Output()
	check(err)
	return b
}
func collection(tok *q.Tokenizer) []excerpt {
	cal, dev := questionLists()
	var avoid []string
	for _, set := range [][]example{cal, dev, fresh, freshScale} {
		for _, x := range set {
			avoid = append(avoid, x.Question)
		}
	}
	avoid = append(avoid, freePrompts...)
	avoid = append(avoid, freeScale...)
	candidates := map[string][]string{}
	for _, name := range strings.Split(string(gitData("ls-tree", "-r", "--name-only", evaluationCommit)), "\n") {
		var kind string
		switch {
		case filepath.Dir(name) == "internal/prepare" && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go"):
			kind = "go"
		case filepath.Dir(name) == "ja/sarashina/src" && strings.HasSuffix(name, ".rs"):
			kind = "rust"
		case strings.HasPrefix(name, "ja/") && (strings.HasSuffix(name, ".c") || strings.HasSuffix(name, ".S")):
			kind = "c-asm"
		case filepath.Dir(name) == "experiments" && strings.HasSuffix(name, ".md") && name >= "experiments/2026-12-20-" && name < "experiments/2026-12-24":
			kind = "notes"
		default:
			continue
		}
		hash := fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
		candidates[kind] = append(candidates[kind], hash+name)
	}
	var windows []excerpt
	seen := map[string]bool{}
	for _, kind := range []string{"go", "rust", "c-asm", "notes"} {
		files := candidates[kind]
		slices.Sort(files)
		count := 0
		for _, pair := range files {
			name := pair[64:]
			ids := tok.Encode(string(gitData("show", evaluationCommit+":"+name)))
			if len(ids) < before+after {
				continue
			}
			start := (len(ids) - before - after) / 2
			window := slices.Clone(ids[start:][:before+after])
			text := tok.Decode(window)
			if slices.ContainsFunc(avoid, func(s string) bool { return strings.Contains(text, s) }) {
				continue
			}
			key := fmt.Sprint(window[before:])
			if seen[key] {
				continue
			}
			seen[key] = true
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(window))))
			windows = append(windows, excerpt{kind, name, digest, start, window})
			count++
			if count == 6 {
				break
			}
		}
		must(count == 6, "not enough different files for "+kind)
	}
	return windows
}

type fileScore struct {
	Source                              excerpt
	Score                               metric
	Correct, BecameCorrect, BecameWrong int
}
type corpusResult struct {
	Name, ModelSHA                      string
	Files                               []fileScore
	Total                               metric
	Correct, BecameCorrect, BecameWrong int
	DeltaNLL                            float64
	Match95, KL95, DeltaNLL95           [2]float64
	Passed                              bool
}

func interval(x []float64) [2]float64 {
	slices.Sort(x)
	return [2]float64{x[len(x)/40], x[len(x)*39/40-1]}
}
func resample(out *corpusResult, base []fileScore) {
	rnd := rand.New(rand.NewPCG(24, 32))
	const repeats = 10000
	ma, kl, diff := make([]float64, repeats), make([]float64, repeats), make([]float64, repeats)
	for t := range repeats {
		for cat := range 4 {
			for range 6 {
				i := cat*6 + rnd.IntN(6)
				s := out.Files[i].Score
				ma[t] += float64(s.Match) / float64(s.N) / 24
				kl[t] += s.KL / 24
				diff[t] += (s.NLL - base[i].Score.NLL) / 24
			}
		}
	}
	out.Match95 = interval(ma)
	out.KL95 = interval(kl)
	out.DeltaNLL95 = interval(diff)
}

func runWindows(d decision, set []excerpt, ref [][]float32, base *corpusResult) corpusResult {
	var b []byte
	if base == nil {
		b = original()
	} else {
		buf, hash := decompressFile(path(d.File.Name + ".qfc"))
		must(hash == d.File.ArchiveSHA && d.Dev.ModelSHA == fmt.Sprintf("%x", sha256.Sum256(buf)), "wrong corpus model")
		b = buf
	}
	m, err := q.Expand(b)
	check(err)
	b = nil
	result := corpusResult{Name: d.Dev.Name, ModelSHA: d.Dev.ModelSHA}
	for i, w := range set {
		r := reference{m: m}
		z := r.forward(w.ids[:before+after-1], after)
		if base == nil {
			ref[i] = z
		}
		f := fileScore{Source: w}
		for j, target := range w.ids[before:] {
			x, y := ref[i][q.V*j:][:q.V], z[q.V*j:][:q.V]
			a, _ := top(x)
			c, _ := top(y)
			if c == target {
				f.Correct++
				if a != target {
					f.BecameCorrect++
				}
			} else if a == target {
				f.BecameWrong++
			}
			f.Score.add(compare(x, y, target))
		}
		result.Total.add(f.Score)
		result.Correct += f.Correct
		result.BecameCorrect += f.BecameCorrect
		result.BecameWrong += f.BecameWrong
		f.Score = f.Score.mean()
		result.Files = append(result.Files, f)
	}
	result.Total = result.Total.mean()
	if base == nil {
		base = &result
	}
	must(result.Correct-base.Correct == result.BecameCorrect-result.BecameWrong, "flip count mismatch")
	result.Passed = acceptance(base.Total, result.Total)
	result.DeltaNLL = result.Total.NLL - base.Total.NLL
	resample(&result, base.Files)
	fmt.Printf("%s n=%d agree=%d correct=%d (+%d/-%d) KL %.7f ΔNLL %+.6f match95 [%.4f %.4f] pass=%v\n",
		result.Name, result.Total.N, result.Total.Match, result.Correct, result.BecameCorrect, result.BecameWrong,
		result.Total.KL, result.DeltaNLL, result.Match95[0], result.Match95[1], result.Passed)
	return result
}
func corpus() {
	var a, b, c decision
	readStudy("locked-prune", &a)
	readStudy("locked-scale", &b)
	readStudy("peak-s7-p00", &c.File)
	c.Dev = trial{Name: "s7-p00", ModelSHA: c.File.ModelSHA}
	tok, err := q.OpenTokenizer(*source)
	check(err)
	data := collection(tok)
	save("windows.json", data)
	refs := make([][]float32, len(data))
	start := time.Now()
	result := []corpusResult{runWindows(decision{Dev: trial{Name: "Q4", ModelSHA: baseSHA}}, data, refs, nil)}
	save("corpus.json", result)
	for _, d := range []decision{a, b, c} {
		runtime.GC()
		result = append(result, runWindows(d, data, refs, &result[0]))
		save("corpus.json", result)
		fmt.Printf("  elapsed %.1fs\n", time.Since(start).Seconds())
	}
}
