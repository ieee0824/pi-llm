//go:build ignore

package main

import "testing"

func TestComboOrder(t *testing.T) {
	var rows []sample
	for i, v := range []string{"old", "g", "price", "gr", "gr", "price", "g", "old"} {
		for j := range 8 {
			p := i / 4
			order := []string{"AD", "DA"}[j%2]
			for _, opt := range order {
				proposals := 11 + j + p
				if v == "price" || v == "gr" {
					proposals += 6
				}
				rows = append(rows, sample{stage: "check", q: (j+3*p)%8 + 1, variant: v, block: v, opt: string(opt), pass: p + 1,
					answer: answer{s: map[string]int{"tokens": 41, "proposed": proposals, "verified": 8}}})
			}
		}
	}
	if got := comboNames(rows); got != [4]string{"old", "g", "price", "gr"} {
		t.Fatal(got)
	}
	expectReject(t, func() { comboNames(rows[:127]) })
	rows[96].s["verified"]++
	expectReject(t, func() { comboNames(rows) })
	rows[96].s["verified"]--
	rows[112].opt = "D"
	expectReject(t, func() { comboNames(rows) })
}
