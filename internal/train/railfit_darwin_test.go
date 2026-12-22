//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func fitValidate(t *testing.T, c pixelCodec) []railPair {
	t.Helper()
	mustWiki(os.MkdirAll(fitRoot, 0755))
	train := fitExamples()
	held := fitTransfer()
	for _, group := range []struct {
		name string
		rows []railPair
	}{{"train", train}, {"held", held}} {
		var b strings.Builder
		for _, r := range group.rows {
			for i, p := range r.Prompt {
				for _, ch := range p + r.End[i] {
					if _, ok := c.ids[ch]; !ok {
						t.Fatal("unknown", string(ch), p)
					}
				}
			}
			v, e := json.Marshal(r)
			mustWiki(e)
			fmt.Fprintln(&b, string(v))
		}
		fmt.Printf("%s %d pairs SHA256 %x\n", group.name, len(group.rows), sha256.Sum256([]byte(b.String())))
		mustWiki(os.WriteFile(fitRoot+group.name+".jsonl", []byte(b.String()), 0644))
	}
	return train
}

func TestRailFitMaterials(t *testing.T) {
	if os.Getenv("RAIL_FIT") != "make" {
		t.Skip("RAIL_FIT=make")
	}
	t.Chdir("../..")
	_, c := railLoad(t)
	fitValidate(t, c)
}

// The Metal inference pass already computes dCE/dlogits. Scale only the
// answer row in each column before dispatching the ordinary reverse graph.
func fitWeighted(g *metalDevice, m *model, c pixelCodec, seq [][]symbol, ans [2]int, weight int) (metrics, error) {
	r, e := g.pixelBatch(m, c, seq, false)
	if e != nil {
		return r, e
	}
	op := g.forward[g.inferenceEnd-1]
	if int(op.args[0]) != g.labels || int(op.args[3]) != g.losses || int(op.args[5]) != c.widths[0] {
		panic("unexpected loss layout")
	}
	for i, a := range ans {
		row := i*g.length + a - 1
		if a < 1 || a >= len(seq[i]) || int(g.mem[g.labels+row]) != seq[i][a][0] {
			panic("bad answer")
		}
		idx := int(op.args[2]) + row*c.widths[0]
		for j := range c.widths[0] {
			g.mem[idx+j] *= float32(weight)
		}
		r.n += weight - 1
		r.loss += float64(weight-1) * float64(g.mem[g.losses+row])
	}
	plan := g.forward
	defer func() { g.forward = plan }()
	g.forward = plan[g.inferenceEnd:]
	return r, g.dispatch(m, true)
}

func fitBatch(c pixelCodec, block []symbol, r *railPair) ([][]symbol, [2]int) {
	seq := nightSplit(block, 128)
	var ans [2]int
	if r != nil {
		for i, p := range r.Prompt {
			seq[i] = slices.Clone(seq[i])
			text := c.encode(p + r.End[i])
			ans[i] = len(text) - 5
			if len(text) > len(seq[i]) || text[ans[i]] != c.encode(r.End[i])[0] {
				panic("answer position")
			}
			copy(seq[i], text)
		}
	}
	return seq, ans
}

func TestRailFit(t *testing.T) {
	mode := os.Getenv("RAIL_FIT")
	if mode != "run" && mode != "check" {
		t.Skip("RAIL_FIT=run")
	}
	t.Chdir("../..")
	_, c := railLoad(t)
	rel := fitValidate(t, c)
	books, _, _, hash := novelCorpus(t, c, true)
	blocks := blockEpoch(books, 42, 256)
	fp := novelFingerprint(256, "cool", hash)
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	for _, arm := range []string{"B", "C", "D"} {
		m, codec := railLoad(t)
		if m.count() != 996612 || codec.Alphabet != c.Alphabet {
			t.Fatal("shape")
		}
		opt := newOptimizer(m)
		checkNovelState(t, opt, nightRoot+"cool256/20480", fp, 135168)
		if mode == "check" {
			seq, ans := fitBatch(c, blocks[0], &rel[0])
			base, e := g.pixelBatch(m, c, seq, true)
			mustWiki(e)
			grads := map[string][]float32{}
			for _, k := range m.names {
				grads[k] = slices.Clone(m.w[k].g)
			}
			test, e := fitWeighted(g, m, c, seq, ans, 1)
			mustWiki(e)
			if test != base {
				t.Fatal("loss mismatch")
			}
			for _, k := range m.names {
				if !slices.Equal(grads[k], m.w[k].g) {
					t.Fatal("gradient mismatch", k)
				}
			}
			focus, e := fitWeighted(g, m, c, seq, ans, 64)
			mustWiki(e)
			if focus.n != 382 || focus.loss <= base.loss || slices.Equal(grads["embed.weight"], m.w["embed.weight"].g) {
				t.Fatal("weighting")
			}
			// Independent check by restricting the loss to just the two answer
			// symbols. Causality makes their gradients independent of trailing text.
			for _, k := range m.names {
				for i, v := range m.w[k].g {
					grads[k][i] = (v - grads[k][i]) / 63
				}
			}
			answerOnly := [][]symbol{seq[0][:ans[0]+1], seq[1][:ans[1]+1]}
			isolated, e := g.pixelContext(m, c, answerOnly, ans[:], true)
			mustWiki(e)
			if isolated.n != 2 || math.Abs((focus.loss-base.loss)/63-isolated.loss) > 1e-4 {
				t.Fatal("isolated answer loss")
			}
			var diff, total float64
			for _, k := range m.names {
				for i, v := range m.w[k].g {
					diff += math.Pow(float64(v-grads[k][i]), 2)
					total += float64(v) * float64(v)
				}
			}
			relative := math.Sqrt(diff / total)
			if !(relative < 1e-4) {
				t.Fatal("isolated gradient", relative)
			}
			t.Log("unit weight matches original gradients", base.n, focus.n, "relative answer gradient error", relative)
			return
		}
		fitContinue(t, g, m, c, opt, arm, fitRoot+arm, blocks, rel)
	}
}

// Use the same data schedule and optimizer for tied and untied-depth runs.
func fitContinue(t *testing.T, g *metalDevice, m *model, c pixelCodec, opt *optimizer, arm, path string, blocks [][]symbol, rel []railPair) {
	var log strings.Builder
	fmt.Fprintln(&log, "condition,step,unweighted_bits_per_token,answer_bits,answer_top1_pct,elapsed_s")
	start := time.Now()
	var bits, abloss float64
	var seen, hit, num int
	for step := 1; step <= fitSteps; step++ {
		var example *railPair
		if arm != "B" && step%2 == 0 {
			example = &rel[step/2-1]
		}
		seq, ans := fitBatch(c, blocks[step-1], example)
		var r metrics
		var e error
		if example != nil && arm == "D" {
			r, e = fitWeighted(g, m, c, seq, ans, 64)
		} else {
			r, e = g.pixelBatch(m, c, seq, true)
		}
		mustWiki(e)
		if example != nil {
			for i, a := range ans {
				row := i*g.length + a - 1
				abloss += float64(g.mem[g.losses+row]) / math.Ln2
				hit += int(g.mem[g.hits+row])
				num++
			}
		}
		for _, v := range g.mem[g.losses : g.losses+g.rows] {
			bits += float64(v) / math.Ln2
		}
		seen += g.rows
		lr := 0.000025 + 0.0001125*(1+math.Cos(math.Pi*float64(step-64)/(fitSteps-64)))
		if step <= 64 {
			lr = 0.000025 + 0.000225*float64(step)/64
		}
		mustWiki(opt.update(r.n, opt.step, lr, true))
		if step == 16 || step%128 == 0 {
			ansStats := "NA,NA"
			if num > 0 {
				ansStats = fmt.Sprintf("%.6f,%.4f", abloss/float64(num), 100*float64(hit)/float64(num))
			}
			line := fmt.Sprintf("%s,%d,%.6f,%s,%.2f\n", arm, step, bits/float64(seen), ansStats, time.Since(start).Seconds())
			fmt.Print(line)
			log.WriteString(line)
			mustWiki(os.WriteFile(path+".csv", []byte(log.String()), 0644))
			bits, abloss, seen, hit, num = 0, 0, 0, 0, 0
		}
		if step%512 == 0 {
			meta, e := json.Marshal(c)
			mustWiki(e)
			key := fmt.Sprintf("%s-%04d", path, step)
			mustWiki(os.WriteFile(key+".json", meta, 0644))
			mustWiki(m.export(key + ".safetensors"))
			restored, decoded, e := loadPixel(key)
			mustWiki(e)
			if decoded.Loop != c.Loop || decoded.Alphabet != c.Alphabet || decoded.Mode != c.Mode {
				t.Fatal("metadata mismatch", key)
			}
			for _, k := range m.names {
				if !slices.Equal(m.w[k].x, restored.w[k].x) {
					t.Fatal("round trip", k)
				}
			}
		}
	}
}
