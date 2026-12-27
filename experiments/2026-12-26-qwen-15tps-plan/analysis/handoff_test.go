//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestPanelCosts(t *testing.T) {
	rows := diagnosticSamples("bus")
	for i, r := range rows {
		if r.variant == "width5" {
			rows[i].variant = "concur"
		} else {
			rows[i].variant = "serial"
		}
		for w := 0; w < 2; w++ {
			for k := 0; k < 3; k++ {
				for j := 0; j < 10; j++ {
					r.s[fmt.Sprintf("w%d_%d_%d", w, k, j)] = r.s[fmt.Sprintf("w%d_3_%d", w, j)]
				}
			}
		}
	}
	checkDiagnostic(rows, "serial")
	g := summarize(selectRows(rows, "concur", "D", 0, 0))
	j := panelCosts(g, 2)
	if j[0][0] != 8*16*24 || j[4][0] != 4*j[0][0] || j[4][3] != 4*j[0][3] {
		t.Fatal(j)
	}
	defer func() {
		if recover() == nil {
			t.Error("missing 1536-row bank accepted")
		}
	}()
	delete(rows[0].s, "w0_0_3")
	checkDiagnostic(rows, "serial")
}
