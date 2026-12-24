//go:build qwf

package main

import (
	"fmt"
	"runtime"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type decision struct {
	Dev       trial
	File      archiveResult
	Qualified bool
}

func lockPruning() {
	trials := trialsList()
	var originalFile archiveResult
	readStudy("smart-compact", &originalFile)
	must(originalFile.ModelSHA == baseSHA, "wrong baseline")
	selection := decision{Dev: trials[0], File: originalFile}
	var table []archiveResult
	for _, t := range trials[1:] {
		if !t.Passed {
			continue
		}
		b := loadTrial(t)
		c := compressFile(b, "smart-"+t.Name, smart, true)
		table = append(table, c)
		if c.Bytes < selection.File.Bytes {
			selection = decision{t, c, true}
		}
	}
	if !selection.Qualified {
		t := trials[1]
		selection = decision{t, compressFile(loadTrial(t), "smart-diagnostic", smart, true), false}
	}
	save("shortlist.json", table)
	save("locked-prune.json", selection)
	fmt.Printf("frozen %s %d B eligible %v\n", selection.Dev.Name, selection.File.Bytes, selection.Qualified)
}

type rollout struct {
	Prompt, Text string
	IDs          []int
	EOS          bool
}
type report struct {
	Original, Candidate trial
	BaseFree, TrialFree []rollout
	Same                int
	CommonPrefix        []int
}

func rolloutAll(m q.Model, t *q.Tokenizer, prompts []string, limit int) []rollout {
	var items []rollout
	for _, p := range prompts {
		r := reference{m: m}
		x := t.Prompt(p)
		record := rollout{Prompt: p}
		for range limit {
			j, _ := top(r.forward(x, 1))
			record.IDs = append(record.IDs, j)
			if t.IsEOS(j) {
				record.EOS = true
				break
			}
			x = []int{j}
		}
		record.Text = t.Decode(record.IDs[:len(record.IDs)-btoi(record.EOS)])
		items = append(items, record)
	}
	return items
}
func btoi(x bool) int {
	if x {
		return 1
	}
	return 0
}
func heldout(tag string, locked decision, ex []example, greedy []string) {
	t, err := q.OpenTokenizer(*source)
	check(err)
	m, err := q.Expand(original())
	check(err)
	set := examples(t, m, ex, nil)
	base := evaluate(tag+" Q4", nil, set)
	res := report{Original: trial{Name: "Q4", ModelSHA: baseSHA, Passed: true, Score: base}}
	res.BaseFree = rolloutAll(m, t, greedy, 48)
	m = nil
	runtime.GC()
	b, hash := decompressFile(path(locked.File.Name + ".qfc"))
	must(hash == locked.File.ArchiveSHA, "file changed after locking")
	m, err = q.Expand(b)
	check(err)
	v := evaluate(tag+" frozen "+locked.Dev.Name, m, set)
	res.Candidate = makeTrial(locked.Dev.Name, locked.Dev.BasisPoints, locked.Dev.Removed, b, v, base.Total)
	must(res.Candidate.ModelSHA == locked.Dev.ModelSHA, "model changed after locking")
	res.TrialFree = rolloutAll(m, t, greedy, 48)
	for i, r := range res.TrialFree {
		a := res.BaseFree[i]
		if slices.Equal(a.IDs, r.IDs) {
			res.Same++
		}
		common := 0
		for common < min(len(a.IDs), len(r.IDs)) && a.IDs[common] == r.IDs[common] {
			common++
		}
		res.CommonPrefix = append(res.CommonPrefix, common)
	}
	save("heldout-"+tag+".json", res)
	fmt.Printf("delta NLL %+.6f pass %v greedy %d/%d identical common prefix %v\n", res.Candidate.DeltaNLL, res.Candidate.Passed, res.Same, len(greedy), res.CommonPrefix)
}
func checkPruning() {
	questionLists()
	var locked decision
	readStudy("locked-prune", &locked)
	heldout("prune", locked, fresh, freePrompts)
}
