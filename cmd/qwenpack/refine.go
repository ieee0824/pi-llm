package main

import (
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"os"
	"runtime"
	"slices"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Compute statistics for every projection on the unmodified reference.
// The common system prefix still participates in attention for every item.
func extended(t *q.Tokenizer, m q.Model) (q.Importance, q.Correlations) {
	imp, corr := q.Importance{}, q.Correlations{}
	var prefix []int
	for i, p := range slices.Concat(calibrate, moreCode) {
		question := t.Prompt(p.Question)
		if i == 0 {
			prefix = question[:24]
		}
		if !slices.Equal(prefix, question[:24]) {
			panic("unexpected chat prefix")
		}
		answer := t.Encode(p.Answer)
		r := reference{m: m}
		r.observe = func(key string, x []float32, k int) {
			if i > 0 && key != q.Emb {
				x = x[24*k:]
			}
			if imp[key] == nil {
				imp[key] = make([]float64, k)
			}
			a := imp[key]
			for j, v := range x {
				a[j%k] += float64(v) * float64(v)
			}
			corr.Observe(key, x, k)
		}
		r.forward(append(question, answer...), len(answer)+1)
	}
	return imp, corr
}

func qualifies(old, candidate metric, holdout bool) bool {
	if old.N == 0 || old.N != candidate.N || candidate.KL > old.KL*0.9 {
		return false
	}
	if !holdout {
		return candidate.Match >= old.Match
	}
	return (old.Match-candidate.Match)*100 <= old.N && candidate.NLL <= old.NLL+.01
}

// Optional experiment. Save the selection before opening the second
// evaluation set and never replace the deployed boot/model.sfm.
func refine(t *q.Tokenizer, m q.Model) {
	start := time.Now()
	set := examples(t, m, choose, nil)
	report := struct {
		Selection map[string]score
		Examined  string
		Eligible  bool
		Check     map[string]score
		Selected  string
	}{Selection: map[string]score{}, Selected: "C"}
	base := q.Importance{}
	examples(t, m, calibrate, base)
	imp, corr := extended(t, m)
	fmt.Printf("calibration=%d+%d elapsed=%s\n", len(calibrate), len(moreCode), time.Since(start))
	for _, name := range []string{"C", "D", "E"} {
		runtime.GC()
		var b []byte
		var e error
		switch name {
		case "C":
			b, e = q.Pack(m, "C", base)
		case "D":
			b, e = q.Pack(m, "C", imp)
		case "E":
			b, e = q.PackCorrelated(m, imp, corr)
		}
		check(e)
		fmt.Printf("variant=%s elapsed=%s crc=%08x sha256=%x\n", name, time.Since(start), crc32.ChecksumIEEE(b), sha256.Sum256(b))
		write(name+".sfm", b)
		expanded, e := q.Expand(b)
		check(e)
		report.Selection[name] = evaluate(name, expanded, set)
	}
	for _, name := range []string{"D", "E"} {
		c := report.Selection[name].Total
		ok := qualifies(report.Selection["C"].Total, c, false)
		if report.Examined == "" || ok && !report.Eligible || ok == report.Eligible && c.KL < report.Selection[report.Examined].Total.KL {
			report.Examined = name
			report.Eligible = ok
		}
	}
	fmt.Printf("selection fixed: %s eligible=%t\n", report.Examined, report.Eligible)
	save("selection.json", report)
	runtime.GC()
	held := examples(t, m, recheck, nil)
	report.Check = map[string]score{"BF16": evaluate("check BF16", nil, held)}
	for _, name := range []string{"C", report.Examined} {
		b, e := os.ReadFile(path(name + ".sfm"))
		check(e)
		expanded, e := q.Expand(b)
		check(e)
		report.Check[name] = evaluate("check "+name, expanded, held)
	}
	if report.Eligible && qualifies(report.Check["C"].Total, report.Check[report.Examined].Total, true) {
		report.Selected = report.Examined
	}
	fmt.Println("selected:", report.Selected)
	save("refinement.json", report)
}
