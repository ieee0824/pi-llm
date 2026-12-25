//go:build qwenstudy

package main

import (
	"fmt"
	"os"
	"slices"
)

type proposalPlan struct{ m, h, a, s int }

func proposalEval(dst string) (draftModel, []byte) {
	var net draftModel
	load(dst, &net)
	hidD = len(net.W) / inD
	_ = wireMatrix(net.W, inD)
	_ = wireMatrix(net.H, hidD)
	return net, read("build/qwen/boot/model.sfm")
}

func testGroups() [][]sample {
	var dev, valid, broad []sample
	load("dev", &dev)
	load(shard(12), &valid)
	load(broadShard(6), &broad)
	return [][]sample{dev[:2], dev[2:5], dev[5:6], valid, broad}
}
func reuseStudy() {
	dst := "more-8-256"
	if len(os.Args) > 2 {
		dst = os.Args[2]
	}
	net, blob := proposalEval(dst)
	fmt.Printf("Q4 draft=%s. Causal matches exclude the word to be predicted. ms is a proxy, oracle is non-causal.\n", dst)
	for g, group := range testGroups() {
		tags := []string{"base", "runner", "veto", "both", "strong", "oracle"}
		z := make([]proposalPlan, len(tags))
		agree, total := 0, 0
		for _, s := range group {
			n := s.Tail - 1
			if n < 1 {
				continue
			}
			var data draftData
			data.add(blob, []sample{s})
			y := make([]float32, n*outD)
			reluNet(&net, data.x, make([]float32, n*hidD), y, n)
			row := make([]proposed, n)
			off := len(s.IDs) - s.Tail
			for j := range n {
				logits := y[j*outD:][:outD]
				best := soft(logits)
				l, id := suffixGuess(s.IDs[:off+j+1])
				row[j] = proposed{net.Out[best], id, l, s.Top[j+1], logits[best]}
				if s.Top[j] == s.IDs[off+j] {
					agree++
				}
				total++
			}
			for a, tag := range tags {
				z[a].m += n
				prior := map[[2]int]int{}
				for j := 0; j+1 < n; j++ {
					p := row[j]
					cut := float32(.5)
					if off+j+1 >= 112 {
						cut = .75
					}
					id := p.token
					if id < 0 || p.confidence < cut {
						id = -1
						if p.length >= 3 {
							id = p.copy
						}
					}
					if tag == "runner" || tag == "both" {
						// A runner-up is evidence only when the matching shifted
						// suffix already occurred in this request.
						second := s.Runner[j]
						prefix := s.IDs[:off+j+1]
						shifted := append(slices.Clone(prefix), second)
						k, _ := suffixGuess(shifted)
						if id < 0 && k >= 2 {
							id = second
						}
					}
					if id < 0 {
						continue
					}
					key := [2]int{s.IDs[off+j], id}
					if (tag == "veto" || tag == "both") && prior[key] < 0 && p.confidence < .9 && p.length < 4 {
						continue
					}
					if tag == "strong" && p.confidence < .7 && p.length < 4 {
						continue
					}
					if tag == "oracle" && id != p.target {
						continue
					}
					z[a].a++
					if id == p.target {
						z[a].h++
						prior[key]++
						j++
					} else {
						prior[key]--
					}
				}
			}
		}
		for j, o := range z {
			base := 110*float64(o.m-o.a-o.h) + 150*float64(o.a)
			fmt.Printf("group=%d condition=%s correct_prefix=%d/%d hit=%d/%d wasted=%d proxy_ms=%.4f\n", g, tags[j], agree, total, o.h, o.a, o.a-o.h, base/float64(o.m))
		}
	}
}
