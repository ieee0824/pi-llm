//go:build qwenstudy

package main

import (
	"fmt"
	"math"
)

// The target of input t is the *following* prediction. Top and Runner
// refer to the Q4 teacher. No values from position t+1 enter the MLP.
type softRows struct {
	second  []int
	mass    []float32
	weights []float32
}

func (sr *softRows) add(set []sample, blob []byte, labels, table []int, dense bool) {
	vocab := make([]float32, (outD-1)*d)
	if dense {
		for i, t := range labels[:outD-1] {
			embWord(blob, t, vocab[i*d:][:d])
		}
	}
	row := make([]float32, d)
	dot := func(h []float32, id int) float32 {
		embWord(blob, id, row)
		var s float32
		for j, v := range h {
			s += v * row[j]
		}
		return s
	}
	for _, s := range set {
		if s.Tail < 2 {
			continue
		}
		logits := make([]float32, (s.Tail-1)*(outD-1))
		if dense {
			product(s.Hidden[d:], vocab, logits, s.Tail-1, outD-1, d)
		}
		for j := 1; j < s.Tail; j++ {
			a, b := s.Top[j], s.Runner[j]
			z := s.Hidden[j*d:][:d]
			u, v := dot(z, a), dot(z, b)
			if v-u > .002 {
				panic(fmt.Sprint("wrong teacher ", u, v))
			}
			if !dense {
				sr.second = append(sr.second, table[b])
				sr.mass = append(sr.mass, .5/float32(1+math.Exp(float64(u-v))))
				continue
			}
			var sum float64
			off := len(sr.weights)
			for _, x := range logits[(j-1)*(outD-1):][:outD-1] {
				w := math.Exp(float64(x - u))
				sr.weights = append(sr.weights, float32(w))
				sum += w
			}
			var other float64
			if table[a] == outD-1 {
				other++
			}
			if table[b] == outD-1 {
				other += math.Exp(float64(v - u))
			}
			sum += other
			sr.weights = append(sr.weights, float32(other))
			for i := range outD {
				sr.weights[off+i] *= .5 / float32(sum)
			}
		}
	}
}
func makeSoft(method string, blob []byte, labels, table []int, extra, broad, n int) *softRows {
	if method != "soft" && method != "top2" {
		return nil
	}
	var s softRows
	if method == "soft" {
		s.weights = make([]float32, 0, n*outD)
	}
	for i := range 12 + extra + broad {
		name := shard(i)
		if i >= 12+extra {
			name = broadShard(i - 12 - extra)
		} else if i >= 12 {
			name = extendedShard(i - 12)
		}
		var set []sample
		load(name, &set)
		s.add(set, blob, labels, table, method == "soft")
	}
	if len(s.mass)+len(s.weights)/outD != n {
		panic("teacher mismatch")
	}
	return &s
}
func (sr *softRows) subtract(v []float32, i, label int) {
	if sr == nil {
		v[label]--
		return
	}
	if len(sr.mass) != 0 {
		w := sr.mass[i]
		v[label] -= 1 - w
		v[sr.second[i]] -= w
		return
	}
	v[label] -= .5
	for j, x := range sr.weights[i*outD:][:outD] {
		v[j] -= x
	}
}
