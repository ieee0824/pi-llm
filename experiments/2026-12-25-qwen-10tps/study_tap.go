//go:build qwenstudy

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
	"strings"
	"time"
)

// Take the same positions as the output-head inputs, using the normalized
// pre-attention state before any access to a future token.
func tapStudy() {
	m := model()
	names := []string{"dev", shard(12)}
	for i := range 12 {
		names = append(names, shard(i))
	}
	for i := range 8 {
		names = append(names, extendedShard(i))
	}
	if len(os.Args) > 2 && os.Args[2] == "final" {
		names = []string{extendedShard(8)}
	}
	keys := [3]string{}
	for j, l := range []int{5, 12, 20} {
		keys[j] = q.Layer(l, "self_attn.q_proj.weight")
	}
	for _, name := range names {
		var src []sample
		load(name, &src)
		if name == "dev" {
			src = src[:6]
		}
		mid, mix := slices.Clone(src), slices.Clone(src)
		n := 0
		start := time.Now()
		for i, s := range src {
			n += s.Tail
			mix[i].Hidden = make([]float32, d*s.Tail)
			got := 0
			r := reference{m: m, observe: func(key string, x []float32, k int) {
				for t, target := range keys {
					if key != target {
						continue
					}
					if k != d || len(x) != (len(s.IDs)-1)*d || t != got {
						panic("unexpected observation")
					}
					a := x[len(x)-s.Tail*d:]
					if t == 1 {
						mid[i].Hidden = slices.Clone(a)
					}
					for u := range s.Tail {
						for j := t; j < d; j += 3 {
							mix[i].Hidden[u*d+j] = a[u*d+j]
						}
					}
					got++
				}
			}}
			r.forward(s.IDs[:len(s.IDs)-1], 1)
			if got != 3 {
				panic("missing hidden states")
			}
		}
		for j, rows := range [][]sample{mid, mix} {
			p := []string{"mid-", "mix-"}[j] + name
			save(p+".partial", rows)
			check(os.Rename(work+"/"+p+".partial.gob", work+"/"+p+".gob"))
		}
		fmt.Printf("tap %s examples=%d positions=%d seconds=%.2f\n", name, len(src), n, time.Since(start).Seconds())
	}
}

func loadDraftData(dst, name string, x *[]sample) {
	for _, prefix := range []string{"mid-", "mix-"} {
		if strings.HasPrefix(dst, prefix) {
			name = prefix + name
			break
		}
	}
	load(name, x)
}
