//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"os"
	"testing"
)

func TestRailLoopFree(t *testing.T) {
	arms := selectedLoops(t, os.Getenv("LOOP_FREE"))
	t.Chdir("../..")
	mustWiki(os.MkdirAll(loopRoot, 0755))
	var rows []railPair
	for _, r := range loopFresh() {
		if (r.Condition == "direct64" || r.Condition == "reverse64") && r.Scene <= 2 {
			rows = append(rows, r)
		}
	}
	for _, a := range arms {
		m, c := loopLoad(t, a)
		fitFree(t, m, c, loopRoot, a.name, rows)
	}
}
