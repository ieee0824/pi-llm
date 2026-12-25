//go:build qwenstudy

package main

import (
	"fmt"
	"os"
	"slices"
)

func contextStudy() {
	dst := "more-8-256"
	if len(os.Args) > 2 {
		dst = os.Args[2]
	}
	net, blob := proposalEval(dst)
	var known [pieces]bool
	for _, id := range net.Out {
		if id >= 0 {
			known[id] = true
		}
	}
	fmt.Println("Coverage on each teacher-forced position, except the last. Categories overlap. Retrieval is causal.")
	for g, group := range testGroups() {
		var summary [3][10]int
		for _, s := range group {
			var data draftData
			data.add(blob, []sample{s})
			n := len(data.y)
			if n == 0 {
				continue
			}
			y := make([]float32, n*outD)
			reluNet(&net, data.x, make([]float32, n*hidD), y, n)
			for t := range n {
				pre := s.IDs[:len(s.IDs)-s.Tail+t+1]
				last := pre[len(pre)-1]
				label := s.Top[t+1]
				v := y[t*outD:][:outD]
				idx := soft(v)
				ans := net.Out[idx]
				l, copy := suffixGuess(pre)
				threshold := float32(.5)
				if len(pre) >= 112 {
					threshold = .75
				}
				guess := ans
				if ans < 0 || v[idx] < threshold {
					guess = -1
					if l >= 3 {
						guess = copy
					}
				}
				var same [2]float32
				candidate := [2]int{-1, -1}
				same = [2]float32{-1e6, -1e6}
				for i := max(0, t-128); i < t; i++ {
					var score float32
					for j, x := range data.x[t*inD:][:d] {
						score += x * data.x[i*inD+j]
					}
					for k := range 2 {
						if k == 1 && s.Top[i] != last {
							continue
						}
						if score > same[k] {
							candidate[k] = s.Top[i+1]
							same[k] = score
						}
					}
				}
				hit := []bool{true, known[label], ans == label, s.Runner[t] == label, l > 0 && copy == label, l >= 2 && copy == label, candidate[0] == label, candidate[1] == label, slices.Contains(pre, label), slices.Contains(s.Top[max(0, t-11):t+1], label)}
				k := 0
				if guess == -1 {
					k = 1
				} else if guess != label {
					k = 2
				}
				for i, v := range hit {
					if v {
						summary[k][i]++
					}
				}
			}
		}
		for j, x := range summary {
			fmt.Printf("group=%d status=%s n=%d vocab=%d neural=%d second=%d suffix1=%d suffix2=%d similar=%d similar_same=%d prefix=%d recent12=%d\n", g, []string{"would-hit", "unused", "wrong"}[j], x[0], x[1], x[2], x[3], x[4], x[5], x[6], x[7], x[8], x[9])
		}
	}
}
