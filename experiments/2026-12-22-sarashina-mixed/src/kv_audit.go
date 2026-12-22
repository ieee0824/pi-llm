//go:build sarafm

package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"
)

// Supplemental numerical check on frozen weights. Each layer already
// receives the whole input. Reuse one cache slot across layers/questions,
// filling 128 tokens at a time with exactly the same routine as ask-compact.
func (s *storedKV) batchedAttention(begin []int, q, k, v []float32) []float32 {
	out := make([]float32, len(q))
	d := s.Head * s.KV
	for j, start := range begin[:len(begin)-1] {
		s.used = 0
		for i := start; i < begin[j+1]; i += 128 {
			end := min(i+128, begin[j+1])
			y := s.cacheAttention(0, q[i*s.D:end*s.D], k[i*d:end*d], v[i*d:end*d])
			copy(out[i*s.D:], y)
			s.used += end - i
		}
	}
	return out
}
func kvAudit(names []string) {
	require(len(names) == 1, "mix audit-kv model")
	name := names[0]
	d := finalData()
	model := modelFor(name)
	defer model.file.Close()
	w, _ := resident(model)
	a := w.architecture
	a.Layers = 1
	kv := newKV(a, 1024)
	w.attention = kv.batchedAttention
	f, e := os.Open(path("test", "teacher.f32"))
	check(e)
	defer f.Close()
	key := cacheKey(d, w.V)
	require(slices.Equal(read(f, len(key)), key), "teacher cache mismatch")
	byQ, total := scoreBatches(batches(d, 1250, 640), w, f, false, nil)
	n, e := f.Seek(0, 1)
	check(e)
	st, e := f.Stat()
	check(e)
	require(n == st.Size() && total.n == len(d.Targets), "incomplete audit")
	var b bytes.Buffer
	fmt.Fprintln(&b, "question,targets,nll,kl,correct,agree")
	b.WriteString(total.record(0))
	for i, x := range byQ {
		if x.n > 0 {
			b.WriteString(x.record(i))
		}
	}
	check(os.MkdirAll(path("audit"), 0755))
	check(os.WriteFile(path("audit", name+".csv"), b.Bytes(), 0644))
	prev := loadResults("test", name)
	candidate := results{name: name, all: total, per: byQ[1:]}
	res := comparePairs(prev, candidate, loadResults("test", "g512"), loadResults("test", "bf16"), 10000)
	lo, hi := percentiles(res.nll)
	fmt.Printf("name=%s kv=bf16 fp32_nll=%.9f bf16_nll=%.9f delta=%+.9f delta95lo=%+.9f delta95hi=%+.9f kl=%.9f correct=%d agree=%d\n", name, avg(prev.all), avg(total), avg(total)-avg(prev.all), -hi, -lo, div(total), total.correct, total.agree)
}
func init() { actions["audit-kv"] = kvAudit }
