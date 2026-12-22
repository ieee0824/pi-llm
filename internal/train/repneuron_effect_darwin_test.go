//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type rnCondition struct {
	id    string
	sites []int
}

func rnTreatments(top [2][]int, k int) []rnCondition {
	v := []rnCondition{{rnTypes[k], top[k]}}
	for rep := 1; rep <= 3; rep++ {
		v = append(v, rnCondition{fmt.Sprintf("%s_random%d", rnTypes[k], rep), rnControl(top, k, rep)})
	}
	return v
}

type rnEffect struct {
	n, changed, raised int
	sum, sq            float64
}

func rnSingle(t *testing.T, m *model, c pixelCodec, r rnSaved, inputs [][]symbol) {
	var out, detail strings.Builder
	fmt.Fprintln(&out, "group,mask,pass,layer,channel,n,mean_delta_bits,sd_delta_bits,less_likely,top_changed")
	fmt.Fprintln(&detail, "group,row,position,mask,delta_bits,changed")
	for group, key := range rnTypes {
		conditions := rnTreatments(r.Sites, group)
		for i, j := range r.Sites[group] {
			conditions = append(conditions, rnCondition{fmt.Sprintf("rank%d", i+1), []int{j}})
		}
		sums := make([]rnEffect, len(conditions))
		for _, pair := range r.Pairs[group] {
			index, pos := pair[0], pair[1]
			d := rnBegin(m, c, inputs[index])
			z := inputs[index][rnPrefix-1]
			for j := 0; j < pos; j++ {
				d.push(z)
				z = symbol{r.Outputs[index][j], -1, -1, -1}
			}
			base := namesLogits(rnFork(d), z)[256:]
			id := r.Outputs[index][pos] - 256
			if namesTop(base) != id {
				t.Fatal("fixed prefix did not reproduce", key, index, pos)
			}
			bits := namesLoss(base, id)
			for i, cond := range conditions {
				mask := rnSuppressed(cond.sites)
				logits := rnPush(rnFork(d), z, nil, &mask)[256:]
				diff := namesLoss(logits, id) - bits
				changed := qBool(namesTop(logits) != id)
				v := &sums[i]
				v.n++
				v.changed += changed
				v.raised += qBool(diff > 0)
				v.sum += diff
				v.sq += diff * diff
				fmt.Fprintf(&detail, "%s,%d,%d,%s,%.10f,%d\n", key, index, pos, cond.id, diff, changed)
			}
		}
		for i, v := range sums {
			cond := conditions[i]
			p, l, j := -1, -1, -1
			if len(cond.sites) == 1 {
				p, l, j = rnIndex(cond.sites[0])
			}
			n := float64(v.n)
			sd := math.Sqrt(max(0, (v.sq-v.sum*v.sum/n)/(n-1)))
			fmt.Fprintf(&out, "%s,%s,%d,%d,%d,%d,%.9f,%.9f,%d,%d\n", key, cond.id, p, l, j, v.n, v.sum/n, sd, v.raised, v.changed)
		}
		fmt.Printf("%s %s one step n=%d delta bits %.5f changed %d\n", r.Name, key, sums[0].n, sums[0].sum/float64(sums[0].n), sums[0].changed)
	}
	mustWiki(os.WriteFile(rnRoot+r.Name+"-one.csv", []byte(out.String()), 0644))
	mustWiki(os.WriteFile(rnRoot+r.Name+"-one-detail.csv", []byte(detail.String()), 0644))
}

type rnOutcome struct {
	N, Hits, Any, Terminal, Single, Dup4, Resolved, Induced int
	Bits                                                    float64
}

func rnTeacher(m *model, c pixelCodec, x []symbol, mask *rnMask) (float64, int) {
	d := rnBegin(m, c, x)
	hits := 0
	bits := 0.
	for j := 0; j < rnLength; j++ {
		y := rnPush(d, x[rnPrefix-1+j], nil, mask)
		id := x[rnPrefix+j][0]
		hits += qBool(namesTop(y) == id)
		bits += namesLoss(y, id)
	}
	return bits, hits
}

func rnSummaryString(k string, v rnOutcome) string {
	n := v.N
	return fmt.Sprintf("%s,%d,%d,%d,%d,%.7f,%d,%d,%.7f,%d,%d,%.7f,%.7f", k, n, v.Any, v.Terminal, v.Single, pgPct(v.Terminal, n), v.Resolved, v.Induced, pgPct(v.Dup4, 45*n), v.Hits, n*rnLength, pgPct(v.Hits, n*rnLength), v.Bits/float64(n*rnLength))
}

func rnEvaluate(t *testing.T, m *model, c pixelCodec, r rnSaved, inputs [][]symbol, cond rnCondition) rnOutcome {
	var stats rnOutcome
	var out strings.Builder
	fmt.Fprintln(&out, "source,index,any,terminal_period,extent,dup4,changed_from_first_at,bits,hits,output_sha256")
	var raw strings.Builder
	w := csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"index", "prompt", "completion"}))
	mask := rnSuppressed(cond.sites)
	for i, s := range inputs {
		bits, hits := rnTeacher(m, c, s, &mask)
		stats.N++
		stats.Hits += hits
		stats.Bits += bits
		v := rnGenerate(m, c, s, false, &mask)
		text := pgText(c, v.generated[rnPrefix:])
		a := []rune(text)
		base := make([]rune, rnLength)
		first := -1
		for j, x := range r.Outputs[i] {
			base[j] = c.letters[x-256]
			if first < 0 && base[j] != a[j] {
				first = j
			}
		}
		if cond.id == "normal" && first >= 0 {
			t.Fatal("baseline did not reproduce", i)
		}
		p, n := pgPeriod(a)
		prev, _ := pgPeriod(base)
		stats.Resolved += qBool(prev > 0 && p == 0)
		stats.Induced += qBool(prev == 0 && p > 0)
		stats.Any += qBool(v.end >= 0)
		stats.Terminal += qBool(p > 0)
		stats.Single += qBool(p == 1)
		dup := pgDuplicates(a, 4)
		stats.Dup4 += dup
		fmt.Fprintf(&out, "%s,%d,%d,%d,%d,%d,%d,%.9f,%d,%x\n", pgDocs[i/128], i%128, qBool(v.end >= 0), p, n, dup, first, bits, hits, sha256.Sum256([]byte(text)))
		mustWiki(w.Write([]string{fmt.Sprint(i), pgText(c, s[:rnPrefix]), text}))
	}
	w.Flush()
	mustWiki(w.Error())
	base := rnRoot + r.Name + "-" + cond.id
	mustWiki(os.WriteFile(base+"-scores.csv", []byte(out.String()), 0644))
	mustWiki(os.WriteFile(base+"-local.csv", []byte(raw.String()), 0644))
	return stats
}

func TestRepNeuronEffect(t *testing.T) {
	for _, arm := range rnArms(t, "NEURON_EFFECT") {
		start := time.Now()
		m, c, l := pgChecked(t, arm)
		var r rnSaved
		pgJSON(rnRoot+arm+"-trace.json", &r)
		if r.Name != arm || r.Weight != l.WeightHash || len(r.Outputs) != 256 {
			t.Fatal("wrong trace")
		}
		inputs := rnInputs(t, c, "confirm")
		rnSingle(t, m, c, r, inputs)
		cases := []rnCondition{{"normal", nil}}
		for k := range rnTypes {
			cases = append(cases, rnTreatments(r.Sites, k)...)
		}
		var out, groups strings.Builder
		fmt.Fprintln(&out, "mask,n,any,terminal,single,terminal_pct,resolved,induced,dup4_pct,hits,targets,accuracy_pct,bpc")
		fmt.Fprintln(&groups, "mask,pass,layer,channel")
		for _, cond := range cases {
			for _, j := range cond.sites {
				p, l, ch := rnIndex(j)
				fmt.Fprintf(&groups, "%s,%d,%d,%d\n", cond.id, p, l, ch)
			}
		}
		mustWiki(os.WriteFile(rnRoot+arm+"-masks.csv", []byte(groups.String()), 0644))
		for _, cond := range cases {
			path := rnRoot + arm + "-" + cond.id + ".json"
			var stat rnOutcome
			if _, e := os.Stat(path); os.IsNotExist(e) {
				stat = rnEvaluate(t, m, c, r, inputs, cond)
				mustWiki(saveJSON(path, stat))
			} else {
				mustWiki(e)
				pgJSON(path, &stat)
			}
			if stat.N != 256 {
				t.Fatal("missing prompts")
			}
			v := rnSummaryString(cond.id, stat)
			fmt.Fprintln(&out, v)
			fmt.Println(arm, v, time.Since(start).Round(time.Second))
			mustWiki(os.WriteFile(rnRoot+arm+"-effects.csv", []byte(out.String()), 0644))
		}
		if l.WeightHash != pgHash(t, pgRoot+arm+".safetensors") {
			t.Fatal("altered weight")
		}
		for i, k := range r.Sites {
			if len(k) != rnK || !slices.Equal(k, cases[1+i*4].sites) {
				t.Fatal("wrong intervention")
			}
		}
	}
}
