//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
)

func fitModel(t *testing.T, arm string) (*model, pixelCodec) {
	t.Helper()
	if len(arm) != 1 || !strings.Contains("ABCD", arm) {
		t.Fatal(arm)
	}
	m, c := railLoad(t)
	if arm == "A" {
		return m, c
	}
	m2, c2, e := loadPixel(fmt.Sprintf("%s%s-%04d", fitRoot, arm, fitSteps))
	if e != nil || c2.Alphabet != c.Alphabet || m2.count() != m.count() || m.shape != m2.shape {
		t.Fatal("invalid restored model", arm, e)
	}
	return m2, c2
}

func TestRailFitEval(t *testing.T) {
	arm := os.Getenv("RAIL_EVAL")
	if arm == "" {
		t.Skip("RAIL_EVAL=A,B,C or D")
	}
	t.Chdir("../..")
	m, c := fitModel(t, arm)
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	fitEvaluate(t, g, m, c, fitRoot, arm, fitProbes(), longUnseen(c, 513))
}

func fitEvaluate(t *testing.T, g *metalDevice, m *model, c pixelCodec, root, arm string, rows []railPair, samples []longPassage) {
	sort.SliceStable(rows, func(i, j int) bool { return len(rows[i].Prompt[0]) < len(rows[j].Prompt[0]) })
	var out strings.Builder
	fmt.Fprintln(&out, "id,bitsAA,bitsAB,bitsBA,bitsBB,firstA,firstB,rankA,rankB,keepA,keepB")
	for i, r := range rows {
		s := railMetal(t, g, m, c, r)
		fmt.Fprintf(&out, "%s,%.9f,%.9f,%.9f,%.9f,%.9f,%.9f,%d,%d,%t,%t\n", r.id(), s.Bits[0][0], s.Bits[0][1], s.Bits[1][0], s.Bits[1][1], s.Initial[0], s.Initial[1], s.Rank[0], s.Rank[1], s.Kept[0], s.Kept[1])
		if i%160 == 159 {
			fmt.Println(arm, i+1, "pairs")
		}
	}
	mustWiki(os.WriteFile(root+arm+"-scores.csv", []byte(out.String()), 0644))
	if len(samples) != 95 {
		t.Fatal(len(samples))
	}
	byPass, overall := evalWindows(g, m, c, samples, 256, 64)
	out.Reset()
	fmt.Fprintln(&out, "arm,author,book,passage,quarter,bits,correct,tokens")
	for i, row := range byPass {
		for j, s := range row {
			fmt.Fprintf(&out, "%s,%s,%s,%d,%d,%.9f,%d,%d\n", arm, samples[i].group, samples[i].book, i, j+1, s.bits, s.hit, s.count)
		}
	}
	mustWiki(os.WriteFile(root+arm+"-language.csv", []byte(out.String()), 0644))
	last := overall[3]
	if arm == "A" && math.Abs(last.bits/float64(last.count)-4.3883) > 0.0001 {
		t.Fatal("A baseline changed")
	}
	fmt.Println(arm, last.bits/float64(last.count), last.hit, last.count)
}
