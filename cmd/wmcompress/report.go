package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

// Resample authors, carrying all books/windows of each author together.
// Every bootstrap draw uses the same author list for both models.
func intervals(base, other []rowScore, authors []string) (lo, hi, accLo, accHi float64) {
	type delta struct {
		n, h int
		loss float64
	}
	var labels []string
	var clusters []delta
	for i, key := range authors {
		k := slices.Index(labels, key)
		if k < 0 {
			k = len(labels)
			labels = append(labels, key)
			clusters = append(clusters, delta{})
		}
		c := &clusters[k]
		c.n += 63
		c.h += other[i].hits - base[i].hits
		c.loss += other[i].loss - base[i].loss
	}
	rng := rand.New(rand.NewPCG(42, 0))
	const runs = 10000
	losses, hits := make([]float64, runs), make([]float64, runs)
	for i := range runs {
		var draw delta
		for range clusters {
			c := clusters[rng.IntN(len(clusters))]
			draw.n += c.n
			draw.h += c.h
			draw.loss += c.loss
		}
		losses[i] = draw.loss / float64(draw.n)
		hits[i] = 100 * float64(draw.h) / float64(draw.n)
	}
	slices.Sort(losses)
	slices.Sort(hits)
	return losses[249], losses[9749], hits[249], hits[9749]
}

type table struct {
	bytes.Buffer
	w *csv.Writer
}

func (t *table) row(values ...any) {
	if t.w == nil {
		t.w = csv.NewWriter(&t.Buffer)
	}
	fields := make([]string, len(values))
	for i, v := range values {
		if x, ok := v.(float64); ok {
			fields[i] = fmt.Sprintf("%.8f", x)
		} else {
			fields[i] = fmt.Sprint(v)
		}
	}
	check(t.w.Write(fields))
}
func (t *table) save(name string) { t.w.Flush(); check(t.w.Error()); write(name, t.Bytes()) }

func report() {
	var results, windows, examples, inventory table
	var authors, ids []string
	for _, b := range books() {
		for range 4 {
			authors = append(authors, b.Author)
			ids = append(ids, b.ID)
		}
	}
	n := len(authors) * 63
	baseline := parse(read(work+"I8.score"), len(authors))
	refHits, refLoss := sum(baseline)
	q4 := metadata(variants("Q4")[0]).Bytes
	results.row("id", "bytes", "FFN_zero_pct", "hits", "targets", "accuracy_pct", "NLL", "delta_NLL", "lo", "hi", "delta_pp", "lo_pp", "hi_pp", "same_top1", "same_pct", "quality_point", "under_95pct_Q4")
	windows.row("id", "book", "quarter", "correct", "same_top1", "nll_sum")
	examples.row("id", "prompt", "continuation")
	inventory.row("id", "bytes", "ffn_weights", "ffn_zeros", "removed", "masks", "steps", "scales", "fp32", "codes", "other", "sha256", "decoded_sha256")
	for _, v := range variants("all") {
		m := metadata(v)
		s := m.Stats
		zero := ""
		if v.Method != 0 {
			zero = fmt.Sprintf("%.6f", 100*float64(s.Zeros)/float64(s.FFN))
			extra := m.Bytes - s.MaskBytes - s.StepBytes - s.ScaleBytes - s.FPBytes - s.CodeBytes
			inventory.row(v.Name, m.Bytes, s.FFN, s.Zeros, s.Removed, s.MaskBytes, s.StepBytes, s.ScaleBytes, s.FPBytes, s.CodeBytes, extra, m.SHA256, m.DecodedSHA256)
		}
		rows := parse(read(work+v.Name+".score"), len(authors))
		hits, loss := sum(rows)
		same := 0
		for i, r := range rows {
			count := 0
			for j := 0; j < 126; j += 2 {
				if bytes.Equal(r.top[j:j+2], baseline[i].top[j:j+2]) {
					count++
				}
			}
			same += count
			windows.row(v.Name, ids[i], i%4+1, r.hits, count, r.loss)
		}
		lo, hi, a, b := intervals(baseline, rows, authors)
		delta := loss - refLoss
		change := 100 * float64(hits-refHits) / float64(n)
		ok := delta <= 0.10 && change >= -1
		results.row(v.Name, m.Bytes, zero, hits, n, 100*float64(hits)/float64(n), loss, delta, lo, hi, change, a, b, same, 100*float64(same)/float64(n), ok, 100*m.Bytes <= 95*q4)
		fmt.Printf("%-8s %9d B  %4d  %.6f  d %.4f [%.4f,%.4f]  %+.3f pp [%+.3f,%+.3f]  %d same\n", v.Name, m.Bytes, hits, loss, delta, lo, hi, change, a, b, same)
		for i, cont := range strings.Split(strings.TrimSpace(string(read(work+v.Name+".sample"))), "\n") {
			examples.row(v.Name, prompts[i], cont)
		}
	}
	results.save("summary.csv")
	windows.save("windows.csv")
	examples.save("examples.csv")
	inventory.save("size.csv")
}
