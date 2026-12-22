//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestRailFitFree(t *testing.T) {
	arm := os.Getenv("RAIL_FREE")
	if arm == "" {
		t.Skip("RAIL_FREE=A,B,C or D")
	}
	t.Chdir("../..")
	m, c := fitModel(t, arm)
	var rows []railPair
	for _, r := range fitTransfer() {
		if r.Condition == "new64" && r.Scene <= 4 {
			rows = append(rows, r)
		}
	}
	fitFree(t, m, c, fitRoot, arm, rows)
}

func fitFree(t *testing.T, m *model, c pixelCodec, root, arm string, rows []railPair) {
	var s sampleState
	s.start(42)
	z := []float32{0, -2.99, -3}
	s.pick(z, pixelSampling{temperature: 1, k: 20, penalty: 1}, false)
	if z[1] <= 0 || z[2] != 0 {
		t.Fatal("compile with CGO_CFLAGS='-O2 -g -DPIXEL_MIN_P=0.05f'")
	}
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	mustWiki(w.Write([]string{"arm", "id", "side", "seed", "prompt", "generated", "first"}))
	var counts [3]int
	for _, seed := range []uint32{42, 77} {
		for _, r := range rows {
			for i, p := range r.Prompt {
				generated := railGenerate(m, c, p, seed, 32)
				first := 2
				for j, end := range r.End {
					if []rune(generated)[0] == []rune(end)[0] {
						first = i ^ j
					}
				}
				counts[first]++
				mustWiki(w.Write([]string{arm, r.id(), string("AB"[i]), fmt.Sprint(seed), p, generated, []string{"correct", "opposite", "other"}[first]}))
			}
		}
		for _, prompt := range []string{"雨の降る夜", "雪の朝、庭には足跡が二つあった。", "姉が手紙を持って帰って来た。", "山の向こうから"} {
			text := railGenerate(m, c, prompt, seed, 128)
			if arm == "A" && seed == 42 && prompt == "雨の降る夜" && !strings.HasPrefix(text, "も見える。彼はある朝の午後に、今日はその後の旅が") {
				t.Fatal("baseline mismatch")
			}
			mustWiki(w.Write([]string{arm, "story", "", fmt.Sprint(seed), prompt, text, ""}))
		}
	}
	w.Flush()
	mustWiki(w.Error())
	if counts[0]+counts[1]+counts[2] != 128 {
		t.Fatal(counts)
	}
	fmt.Println(arm, "correct/opposite/other", counts)
	mustWiki(os.WriteFile(root+arm+"-free.csv", []byte(buf.String()), 0644))
}
