//go:build qwenstudy

package main

import (
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const home = "build/qwen-goal/"
const previous = "experiments/2026-12-25-qwen-trio-penalty/"
const trained = studyDir + "/assets/"

func fixedQuestions(phase string) (string, int) {
	switch phase {
	case "dev":
		return previous + "dev.txt", 4
	case "check1":
		return previous + "heldout.txt", 8
	default:
		panic("only development prompts are permitted")
	}
}

func histories(phase string) []sample {
	file, number := fixedQuestions(phase)
	prompts := strings.Split(strings.TrimSpace(string(read(file))), "\n")
	if len(prompts) != number {
		panic("questions")
	}
	var rows []sample
	tok := tokenizer()
	for _, c := range []string{"A", "D"} {
		for i, p := range prompts {
			label := fmt.Sprintf("%d-%s", i+1, c)
			s := sample{Kind: label}
			for _, line := range strings.Split(string(read(previous+"device/"+phase+"/"+label+".log")), "\n") {
				f := strings.Fields(line)
				if len(f) < 2 {
					continue
				}
				switch f[0] {
				case "INPUT":
					s.IDs = integers(f[1:])
				case "TOKEN":
					if len(f) != 7 || integers(f[1:2])[0] != len(s.Top)+1 {
						panic("token number")
					}
					s.Top = append(s.Top, integers(f[2:3])[0])
					s.Runner = append(s.Runner, integers(f[4:5])[0])
				}
			}
			if !slices.Equal(s.IDs, tok.Prompt(p)) || len(s.Top) < 2 {
				panic("input mismatch " + label)
			}
			s.IDs = append(s.IDs, s.Top...)
			s.Tail = len(s.Top)
			rows = append(rows, s)
		}
	}
	return rows
}
func projectFixed(phase string) {
	set := histories(phase)
	m := model()
	for i := range set {
		s := &set[i]
		r := reference{m: m, observe: func(k string, x []float32, _ int) {
			if k == q.Emb {
				s.Hidden = slices.Clone(x)
			}
		}}
		// Reference logits are intentionally ignored. Only the committed
		// device history and runner-up, never future targets, drive the router.
		_ = r.forward(s.IDs[:len(s.IDs)-1], s.Tail)
		if len(s.Hidden) != s.Tail*d {
			panic("bad shape")
		}
		fmt.Fprintln(os.Stderr, phase, s.Kind, s.Tail, len(s.Hidden))
	}
	out, e := os.Create(home + phase + "-fixed.gob")
	check(e)
	check(gob.NewEncoder(out).Encode(set))
	check(out.Close())
}

func retrieveFixed(phase string) []sample {
	wanted := histories(phase)
	f, e := os.Open(home + phase + "-fixed.gob")
	check(e)
	var set []sample
	check(gob.NewDecoder(f).Decode(&set))
	check(f.Close())
	if len(set) != len(wanted) {
		panic("count")
	}
	for i, s := range set {
		w := wanted[i]
		if !slices.Equal(s.IDs, w.IDs) || !slices.Equal(s.Runner, w.Runner) || !slices.Equal(s.Top, w.Top) || s.Kind != w.Kind || s.Tail != w.Tail || len(s.Hidden) != s.Tail*d {
			panic("stale cache")
		}
	}
	return set
}

func fp(b []byte) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b)) }
func unpackDraft() draftModel {
	return decodeDraft("search-draft.bin", 512)
}
func decodeDraft(filename string, width int) draftModel {
	raw := read(trained + filename)
	if width < 64 || width%64 != 0 || len(raw) != width*(inD+outD)*5/8+outD*4 {
		panic("bad packed draft dimensions")
	}
	expand := func(m, k int) []float32 {
		dst := make([]float32, m*k)
		for r := range m {
			for g := range k / 32 {
				base := (r/64*(k/32)+g)*1280 + r%64*4
				sc := fp(raw[base+1024:])
				for j := range 32 {
					code := int(raw[base+j/8*256+j%4]>>(j%8/4*4)&15) - 8
					dst[r*k+32*g+j] = sc * float32(code)
				}
			}
		}
		raw = raw[m*k*5/8:]
		return dst
	}
	net := draftModel{W: expand(width, inD), H: expand(outD, width)}
	if len(raw) != outD*4 {
		panic("draft size")
	}
	for i := range outD {
		net.Out = append(net.Out, int(binary.LittleEndian.Uint32(raw[4*i:])))
	}
	return net
}
func main() {
	if len(os.Args) < 3 {
		panic("router project|cost|value|calibration|suffix|third|adapt|lens|discount|blend|lookup dev|check1 [prices.tsv] [selection.tsv]")
	}
	switch os.Args[1] {
	case "lookup":
		if os.Args[2] == "build" {
			makeLookup()
		} else {
			runLookup(os.Args[2], os.Args[3], os.Args[4:])
		}
	case "project":
		projectFixed(os.Args[2])
	case "cost":
		runFixed(os.Args[2], os.Args[3])
	case "value", "calibration":
		runValue(os.Args[2], os.Args[3], os.Args[1] == "calibration")
	case "suffix":
		runSuffix(os.Args[2], os.Args[3])
	case "third":
		runThird(os.Args[2], os.Args[3])
	case "adapt":
		runAdapt(os.Args[2], os.Args[3])
	case "lens":
		runLens(os.Args[2], os.Args[3], os.Args[4:])
	case "discount":
		runDiscount(os.Args[2], os.Args[3], os.Args[4:])
	case "blend":
		runBlend(os.Args[2], os.Args[3], os.Args[4:])
	default:
		panic("unknown action")
	}
}
