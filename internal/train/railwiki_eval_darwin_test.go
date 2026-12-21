//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Primary natural-text score: provide each true preceding character, then
// predict the next. This does not use free-running text or a shortlist.
func namesProseCPU(m *model, c pixelCodec, excerpts []namesExcerpt) []windowScore {
	out := make([]windowScore, len(excerpts))
	var wg sync.WaitGroup
	jobs := make(chan int)
	for range 3 {
		wg.Go(func() {
			for i := range jobs {
				d := decoder(m, c)
				seq := c.encode(excerpts[i].Text)
				var score windowScore
				for j, z := range seq[:len(seq)-1] {
					if j+1 < wikiPromptRunes {
						d.push(z)
						continue
					}
					logits := namesLogits(d, z)
					id := seq[j+1][0]
					score.bits += namesLoss(logits, id)
					score.hit += qBool(namesTop(logits) == id)
					score.count++
				}
				out[i] = score
			}
		})
	}
	for i := range excerpts {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out
}

func TestRailWikiScore(t *testing.T) {
	list := os.Getenv("RN_PROSE")
	if list == "" {
		t.Skip("RN_PROSE=Base,Full-42,Long-42,Wiki-42,Book-42,...")
	}
	t.Chdir("../..")
	_, codec := namesLoad(t, "Base")
	corpus := namesTextData(t, codec)
	for _, key := range strings.Split(list, ",") {
		if strings.Contains(key, "@") {
			t.Fatal("only final weights", key)
		}
		m, c := namesLoad(t, key)
		var raw strings.Builder
		fmt.Fprintln(&raw, "arm,corpus,index,source,offset,bits,hits,n")
		for _, kind := range []string{"Wiki", "Book"} {
			excerpts := corpus[kind+"-test"]
			scores := namesProseCPU(m, c, excerpts)
			var sum windowScore
			for i, s := range scores {
				if s.count != wikiTargetRunes || !finite(s.bits) || s.bits < 0 {
					t.Fatal(key, kind, i, "bad prose score")
				}
				p := excerpts[i]
				fmt.Fprintf(&raw, "%s,%s,%d,%s,%d,%.9f,%d,%d\n", key, kind, i, p.Source, p.Offset, s.bits, s.hit, s.count)
				sum.bits += s.bits
				sum.hit += s.hit
				sum.count += s.count
			}
			fmt.Printf("%s %s n=%d bpc=%.5f correct=%d\n", key, kind, sum.count, sum.bits/float64(sum.count), sum.hit)
		}
		mustWiki(os.WriteFile(namesTextRoot+key+"-prose.csv", []byte(raw.String()), 0644))
	}
}

// Independent dense Metal evaluation. Record all decision differences;
// small differences in the logit reductions must not change the result.
func TestRailWikiParity(t *testing.T) {
	list := os.Getenv("RN_PROSE_PARITY")
	if list == "" {
		t.Skip("RN_PROSE_PARITY=Base,Full-42,...")
	}
	t.Chdir("../..")
	_, codec := namesLoad(t, "Base")
	corpus := namesTextData(t, codec)
	g := loopDevice(t)
	for _, key := range strings.Split(list, ",") {
		m, c := namesLoad(t, key)
		ref := fitCSV(t, namesTextRoot+key+"-prose.csv")
		var report strings.Builder
		fmt.Fprintln(&report, "arm,corpus,n,max_window_bits_diff,window_hit_count_differences")
		for _, kind := range []string{"Wiki", "Book"} {
			ex := corpus[kind+"-test"]
			var maxDiff float64
			diff, n, index := 0, 0, 0
			for chunk := range slices.Chunk(ex, 16) {
				order := make([]int, len(chunk))
				for j := range order {
					order[j] = j
				}
				b, ctx, w := namesTextBatch(c, chunk, order)
				met, e := g.pixelContext(m, c, b, ctx, false)
				mustWiki(e)
				if met.n != w {
					t.Fatal("target count")
				}
				n += met.n
				for j, p := range chunk {
					line := ref[0]
					ref = ref[1:]
					if line[0] != key || line[1] != kind || qInt(line[2]) != index || line[3] != p.Source || qInt(line[4]) != p.Offset || qInt(line[7]) != wikiTargetRunes {
						t.Fatal("score ordering", line)
					}
					bits, hits := 0., 0
					for k := range wikiTargetRunes {
						row := j*g.length + wikiPromptRunes - 1 + k
						bits += float64(g.mem[g.losses+row]) / math.Ln2
						hits += int(g.mem[g.hits+row])
					}
					maxDiff = max(maxDiff, math.Abs(bits-qFloat(line[5])))
					diff += qBool(hits != qInt(line[6]))
					index++
				}
			}
			if !(maxDiff < .01) || n != wikiTargetRunes*wikiTestSamples {
				t.Fatal("prose mismatch", key, kind, maxDiff, n)
			}
			line := fmt.Sprintf("%s,%s,%d,%.9f,%d", key, kind, n, maxDiff, diff)
			fmt.Println(line)
			fmt.Fprintln(&report, line)
		}
		if len(ref) != 0 {
			t.Fatal("extra rows", key)
		}
		mustWiki(os.WriteFile(namesTextRoot+key+"-prose-parity.csv", []byte(report.String()), 0644))
	}
}
