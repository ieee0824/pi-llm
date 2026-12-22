//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"testing"
	"unicode/utf8"
)

// In particular, the previous mixed training batch test did not include
// odd-length intervening clauses. Cover the longest example per length.
func TestGapLengthGradient(t *testing.T) {
	if os.Getenv("GD_CHECK") != "1" {
		t.Skip("GD_CHECK=1")
	}
	t.Chdir("../..")
	gdInputs(t)
	c, g := pgCodec(t), apDevice(t)
	clean := pgRead(t, c, "train")[1][:6]
	negs := []ulNegative{ulMark(clean[2], 18, 19), ulMark(clean[3], 50, 63)}
	a, b, ref := pgInit(c, 773, 320), pgInit(c, 773, 320), pgInit(c, 773, 320)
	for _, arm := range gdArms[1:] {
		samples := map[int]crGroup{}
		lengths := map[int]int{}
		for _, h := range gdOrder(42, arm) {
			gap := utf8.RuneCountInString(h.Gap)
			n := max(utf8.RuneCountInString(h.prompt(0)), utf8.RuneCountInString(h.prompt(1)))
			if lengths[gap] < n {
				lengths[gap] = n
				samples[gap] = h
			}
		}
		for _, gap := range []int{0, 9, 10, 11, 13, 16, 17, 18} {
			h, ok := samples[gap]
			if !ok {
				continue
			}
			raw, neg := ulReference(a, c, clean, negs)
			ans, head := apReference(ref, c, h, true)
			for _, k := range a.names {
				for i, v := range ref.w[k].g {
					a.w[k].g[i] += v
				}
			}
			cleanGPU, answer, pen, attn := apBatch(g, b, c, clean, h, negs, true)
			_, rel, _ := compareMetal(t, a, b, raw, cleanGPU)
			fmt.Printf("%s gap=%d longestPrompt=%d rel=%.8g\n", arm, gap, lengths[gap], rel)
			if !(rel < .0001) || ans.n != answer.n || math.Abs(ans.loss-answer.loss) > .001 || neg.n != pen.n || math.Abs(neg.loss-pen.loss) > .00003 || head.Count != attn.Count || math.Abs(head.Loss-attn.Loss) > .002 || math.Abs(head.Probability-attn.Probability) > .0001 {
				t.Fatal("gradient discrepancy")
			}
		}
	}
}
