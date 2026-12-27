//go:build ignore

package main

import (
	"fmt"
	"math"
	"testing"
)

func TestBudgetIdentity(t *testing.T) {
	s := map[string]int{"one_us": 10, "miss_us": 0, "pair_us": 40}
	for j, name := range sections {
		s["d_"+name] = 5
		for k, n := range []int{1, 0, 4} {
			s[fmt.Sprintf("w%d%d", k, j)] = n
		}
	}
	verifyBudget(answer{s: s}, "known")
	defer func() {
		if recover() == nil {
			t.Fatal("missed crossed timer")
		}
	}()
	s["w11"] = 1
	s["w21"] = 3
	verifyBudget(answer{s: s}, "broken")
}
func TestBudgetCosts(t *testing.T) {
	sum := 0
	for _, v := range traffic {
		sum += v
	}
	if sum*24 != 313786368 {
		t.Fatal("FFN traffic", sum)
	}
	for _, b := range []float64{0, .2, .35} {
		r, c := requiredRate(106, 131, 128, b)
		if math.Abs((1-(2+b)*r)*106+b*r*131+r*128-1000./15) > 1e-9 || math.Abs(c*(2+b)-1) > 1e-12 {
			t.Fatal(r, c)
		}
	}
	if v, _ := requiredRate(106, 230, 212, 0); !math.IsInf(v, 1) {
		t.Fatal(v)
	}
	if v, _ := requiredRate(65, 74, 84, .3); v != 0 {
		t.Fatal(v)
	}
	if residualMS(1, 6, 3, 2, "main") != 10 || residualMS(1, 6, 3, 8, "main") != 12 || residualMS(1, 6, 3, 2, "all") != 2 {
		t.Fatal("overlap counted twice")
	}
	if floorMS(1, 1, math.Inf(1), 0) != 0 || floorMS(1, 1, 3, 0) != 20.64384 || floorMS(1, 1, math.Inf(1), 1) != 18.84192 {
		t.Fatal("units", floorMS(1, 1, 3, 0), floorMS(1, 1, math.Inf(1), 1))
	}
}
