//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// Test a repeated cue with two one-token completions. For a fixed-length
// teacher-forced input, only the final rebuilt window can affect the logits.
func TestLongRecall(t *testing.T) {
	if os.Getenv("LONG_RECALL") == "" {
		t.Skip("LONG_RECALL required")
	}
	t.Chdir("../..")
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	tasks := [][2]string{
		{"私が飼っているのは", "猫犬"}, {"この花の色は", "赤白"}, {"私の好きな季節は", "春秋"},
		{"私の家の前にあるのは", "山川"}, {"私が買ったのは", "本靴"}, {"部屋にいたのは", "父母"},
		{"私の行きたい所は", "海町"}, {"先に帰ったのは", "兄姉"}, {"私の好きな飲み物は", "茶酒"},
		{"窓の外に見えたのは", "月星"}, {"今朝降っていたのは", "雨雪"}, {"私が手に持っていたのは", "紙筆"},
	}
	filler := strings.Repeat("それからしばらくの間、私はそこで一人でいろいろなことを考えていた。いつのまにかあたりはすっかり静かになって、遠くからかすかに人の声が聞こえた。けれども、その時にはまだ何も知らなかったのである。", 15)
	var csv strings.Builder
	fmt.Fprintln(&csv, "window,overlap,input_tokens,active_tokens,task,pair,bits_a_over_b_given_a,bits_a_over_b_given_b")
	for _, cfg := range []struct {
		path string
		n, o int
	}{{nightBase + "-4096", 16, 8}, {nightRoot + "cool256/20480", 256, 64}} {
		m, c, e := loadPixel(cfg.path)
		mustWiki(e)
		if cfg.n == 256 {
			testPairBinding(t, g, m, c, tasks, c.encode(filler))
		}
		for _, length := range []int{32, 64, 128, 192, 256, 257, 320, 512, 768, 1024} {
			active := length
			for active > cfg.n {
				active -= cfg.n - cfg.o
			}
			hit, both, shift := 0, 0, 0
			for i, p := range tasks {
				pair := c.encode(p[1])
				if len(pair) != 2 || pair[0][0] < 256 || pair[1][0] < 256 {
					t.Fatal("not single symbols", p)
				}
				gap := length - len(c.encode(p[0]+p[0]+"だ。。")) - 1
				if gap < 0 {
					t.Fatal(p)
				}
				var batch [][]symbol
				for _, answer := range pair {
					seq := append(c.encode(p[0]), answer)
					seq = append(seq, c.encode("だ。")...)
					seq = append(seq, c.encode(filler)[:gap]...)
					seq = append(seq, c.encode("。"+p[0])...)
					if len(seq) != length {
						t.Fatal("length", len(seq), length)
					}
					for _, target := range pair {
						batch = append(batch, append(slices.Clone(seq[length-active:]), target))
					}
				}
				_, e := g.pixelBatch(m, c, batch, false)
				mustWiki(e)
				diff := func(row int) float64 {
					a := g.losses + (row+1)*active - 1
					return (float64(g.mem[a+active]) - float64(g.mem[a])) / math.Ln2
				}
				a, b := diff(0), diff(2)
				if slices.Equal(batch[0], batch[2]) && math.Abs(a-b) > 1e-5 {
					t.Fatal("same context, divergent scores")
				}
				if a > 0 {
					hit++
				}
				if b < 0 {
					hit++
				}
				if a > 0 && b < 0 {
					both++
				}
				if a-b > 1e-5 {
					shift++
				}
				fmt.Fprintf(&csv, "%d,%d,%d,%d,%d,%s,%.8f,%.8f\n", cfg.n, cfg.o, length, active, i, p[1], a, b)
			}
			fmt.Printf("w%d length=%d active=%d hit=%d/24 both=%d/12 shift=%d/12\n", cfg.n, length, active, hit, both, shift)
		}
	}
	mustWiki(os.WriteFile("experiments/2026-12-20-long-generation-recall.csv", []byte(csv.String()), 0644))
}

func testPairBinding(t *testing.T, g *metalDevice, m *model, c pixelCodec, tasks [][2]string, filler []symbol) {
	var csv strings.Builder
	fmt.Fprintln(&csv, "length,pair,question,log_odds_ab,log_odds_ba")
	cues := []string{"太郎が選んだのは", "次郎が選んだのは"}
	for _, length := range []int{64, 128, 192, 256, 257, 512, 1024} {
		active := length
		for active > 256 {
			active -= 192
		}
		hits, bound := 0, 0
		var directional [2]int
		for _, task := range tasks {
			pair := []rune(task[1])
			var changes [2]float64
			for q, cue := range cues {
				var batch [][]symbol
				for j := range 2 {
					seq := c.encode(fmt.Sprintf("%s%cだ。%s%cだ。", cues[0], pair[j], cues[1], pair[1-j]))
					ending := c.encode("。" + cue)
					seq = append(seq, filler[:length-len(seq)-len(ending)]...)
					seq = append(seq, ending...)
					for _, target := range c.encode(task[1]) {
						batch = append(batch, append(slices.Clone(seq[length-active:]), target))
					}
				}
				_, e := g.pixelBatch(m, c, batch, false)
				mustWiki(e)
				odds := func(row int) float64 {
					k := g.losses + (row+1)*active - 1
					return (float64(g.mem[k+active]) - float64(g.mem[k])) / math.Ln2
				}
				a, b := odds(0), odds(2)
				fmt.Fprintf(&csv, "%d,%s,%d,%.8f,%.8f\n", length, task[1], q, a, b)
				if q == 1 {
					a, b = b, a
				}
				if a > 0 {
					hits++
				}
				if b < 0 {
					hits++
				}
				changes[q] = a - b
				if a-b > 1e-5 {
					directional[q]++
				}
			}
			if changes[0] > 1e-5 && changes[1] > 1e-5 {
				bound++
			}
		}
		fmt.Printf("binding length=%d hit=%d/48 shift=%v both=%d/12\n", length, hits, directional, bound)
	}
	mustWiki(os.WriteFile("experiments/2026-12-20-long-generation-binding.csv", []byte(csv.String()), 0644))
}
