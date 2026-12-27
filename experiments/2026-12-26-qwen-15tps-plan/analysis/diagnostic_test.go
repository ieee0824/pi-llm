//go:build ignore

package main

import (
	"fmt"
	"maps"
	"testing"
)

func diagnosticSamples(variant string) []sample {
	var rows []sample
	for _, name := range []string{"width5", variant} {
		for pass := 1; pass <= 2; pass++ {
			for q := 1; q <= 4; q++ {
				// 40 steps, 8 verified, 16 proposals and 16 ordinary calls.
				s := map[string]int{"tokens": 41, "verified": 8, "proposed": 16, "decode_us": 1000000}
				for w := 0; w < 2; w++ {
					for j, v := range []int{384, 3840, 4224, 1920, 384, 0, 0, 0, 0, 0} {
						s[fmt.Sprintf("w%d_3_%d", w, j)] = v
					}
					if name == "width5" {
						continue
					}
					if name == "bus" {
						for k := 0; k < 6; k++ {
							for j, v := range (busRow{64, 640, 704, 320, 64}) {
								s[fmt.Sprintf("b%d_%d", w*6+k, j)] = v
							}
						}
					} else {
						for k := 0; k < 8; k++ {
							out := 4608 * (w + 1)
							if name == "sweep" && sweepSteps[k] != 0 {
								out = 192
							}
							a := mirrorRow{48, 480, 528, 240, 48, 192, 0, 0, 0, 0, 0, 48 * out, 0}
							for j, v := range a {
								s[fmt.Sprintf("z%d_%d", w*8+k, j)] = v
							}
						}
					}
				}
				rows = append(rows, sample{stage: "dev", variant: name, pass: pass, q: q, opt: "D", answer: answer{s: s}})
			}
		}
	}
	return rows
}

func TestCheckDiagnostic(t *testing.T) {
	for _, variant := range []string{"bus", "mirror", "sweep"} {
		rows := diagnosticSamples(variant)
		checkDiagnostic(rows, variant)
		for _, failure := range []string{"count", "pass", "variant", "question", "proposals", "jobs"} {
			func() {
				a := append([]sample(nil), rows...)
				a[13].s = maps.Clone(a[13].s)
				switch failure {
				case "count":
					a = a[1:]
				case "pass":
					a[13].pass = 1
				case "variant":
					a[13].variant = "width5"
				case "question":
					a[13].q = 0
				case "proposals":
					a[13].s["proposed"]++
				case "jobs":
					a[13].s["w0_3_0"]--
				}
				defer func() {
					if recover() == nil {
						t.Errorf("%s failed to reject %s", variant, failure)
					}
				}()
				checkDiagnostic(a, variant)
			}()
		}
	}
}
