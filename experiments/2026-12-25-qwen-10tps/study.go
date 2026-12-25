//go:build qwenstudy

// Offline QW41 head analysis. Built by study.sh with the qwenpack forward.
// The last-layer queries are always from full-context teacher forcing.
package main

import (
	"crypto/sha256"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	old      = "experiments/2026-12-25-qwen-5tps"
	studyDir = "experiments/2026-12-25-qwen-10tps"
	work     = "build/qwen-10tps"
	snapshot = "5612de581b372482b19626b2ba95f7c140ef33a3"
	pieces   = 151665
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func read(name string) []byte { b, e := os.ReadFile(name); check(e); return b }
func model() q.Model {
	b := read("build/qwen/boot/model.sfm")
	if crc32.ChecksumIEEE(b) != 0xbe34a60c || len(read("build/qwen/assets/offsets.bin"))/4-1 != pieces {
		panic("wrong QW41 C assets")
	}
	m, err := q.Expand(b)
	check(err)
	return m
}
func tokenizer() *q.Tokenizer {
	t, e := q.OpenTokenizer("build/asm-comparison/qwen-0.5b")
	check(e)
	return t
}
func save(file string, x any) {
	f, e := os.Create(work + "/" + file + ".gob")
	check(e)
	check(gob.NewEncoder(f).Encode(x))
	check(f.Close())
}
func load(file string, x any) {
	f, e := os.Open(work + "/" + file + ".gob")
	check(e)
	check(gob.NewDecoder(f).Decode(x))
	check(f.Close())
}
func gitFile(file string) []byte {
	b, e := exec.Command("git", "show", snapshot+":"+file).Output()
	check(e)
	return b
}

type sample struct {
	Kind        string
	IDs         []int // input (including prefix), followed by target tokens
	Tail        int
	Hidden      []float32
	Top, Runner []int
}

func devSet() []sample {
	var samples []sample
	for _, name := range []string{"final-pair", "final", "final-512"} {
		for _, p := range traces(old + "/" + name + ".log") {
			samples = append(samples, sample{Kind: name, IDs: append(slices.Clone(p.input), p.output...), Tail: len(p.output)})
		}
	}
	tok := tokenizer()
	var windows []struct {
		Category, File, WindowSHA string
		StartToken                int
	}
	check(json.Unmarshal(read("experiments/2026-12-24-qwen-fmatrix/windows.json"), &windows))
	for _, w := range windows {
		ids := tok.Encode(string(gitFile(w.File)))[w.StartToken:][:224]
		if fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(ids)))) != w.WindowSHA {
			panic("window mismatch " + w.File)
		}
		samples = append(samples, sample{Kind: w.Category, IDs: slices.Clone(ids), Tail: 128})
	}
	if len(samples) != 30 {
		panic("development size")
	}
	return samples
}
func extract(set []sample) {
	m := model()
	for i := range set {
		s := &set[i]
		r := reference{m: m, observe: func(key string, x []float32, k int) {
			if key == q.Emb {
				s.Hidden = slices.Clone(x)
			}
		}}
		y := r.forward(s.IDs[:len(s.IDs)-1], s.Tail)
		hits := 0
		for j := range s.Tail {
			a, b := top(y[j*q.V:][:pieces])
			s.Top = append(s.Top, a)
			s.Runner = append(s.Runner, b)
			if a == s.IDs[len(s.IDs)-s.Tail+j] {
				hits++
			}
		}
		fmt.Printf("%d kind=%s prefix=%d top1_label=%d/%d\n", i+1, s.Kind, len(s.IDs)-s.Tail, hits, s.Tail)
	}
}
func main() {
	if len(os.Args) < 2 {
		panic("extract | screen")
	}
	switch os.Args[1] {
	case "recall":
		recallStudy()
	case "recheck":
		recheckStudy()
	case "safety":
		safetyStudy()
	case "tune":
		tuneStudy()
	case "white":
		whiteStudy()
	case "route":
		routeStudy()
	case "audit":
		auditStudy()
	case "routedata":
		routedataStudy()
	case "context":
		contextStudy()
	case "basis":
		basisStudy()
	case "rescue":
		rescueStudy()
	case "reuse":
		reuseStudy()
	case "missing":
		missingStudy()
	case "frontier":
		frontierStudy()
	case "broad":
		broadStudy()
	case "neighbors":
		neighborStudy()
	case "bands":
		bandStudy()
	case "final":
		finalStudy()
	case "tap":
		tapStudy()
	case "tail":
		tailStudy()
	case "classify":
		classifyStudy()
	case "tailfit":
		tailFit()
	case "risk":
		riskStudy()
	case "pointer":
		pointerStudy()
	case "draftpack":
		packDraft()
	case "draft":
		draftStudy()
	case "prune":
		pruneStudy()
	case "guard":
		guardStudy()
	case "freq":
		freqStudy()
	case "extended":
		runTeacher(morePrompts(), 192, extendedShard)
	case "teacher":
		teacher()
	case "calibrate":
		set := fitData()
		extract(set)
		save("calibration", set)
	case "extract":
		set := devSet()
		extract(set)
		save("dev", set)
	case "table":
		tableStudy()
	case "rank":
		rankStudy()
	case "half":
		verifyHalf()
	case "scales":
		census()
	case "screen":
		var set []sample
		load("dev", &set)
		screen(set)
	default:
		panic("unknown command")
	}
}
