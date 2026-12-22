//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"math"
	"os"
	"slices"
	"testing"
)

func ncRead(t *testing.T, root, base string, seed int) ncResult {
	var v ncResult
	name := pgName(base, seed)
	pgJSON(root+name+"-eval.json", &v)
	if v.Name != name || v.Base != base || v.Seed != seed || v.Manifest != ncManifest || len(v.Weight) != 64 || len(v.Rows) != 2*ncN || len(v.Dev) != len(ncGrid()) || v.Mix != ncChoose(v.Dev) {
		t.Fatal("manifest", name)
	}
	for i, p := range ncGrid() {
		q := v.Dev[i]
		if p.Mix != q.Mix || !finite(q.Bits) || q.Bits <= 0 {
			t.Fatal("calibration")
		}
	}
	for j, row := range v.Rows {
		if len(row.Digest) != 64 {
			t.Fatal("input hash", j)
		}
		for _, z := range row.Out {
			if len(z.Hash) != 64 || z.Event < 0 || z.Event > 1 || z.Dup4 < 0 || z.Dup4 > ncGen-4 || z.FromPrompt < 0 || z.FromPrompt > ncGen-3 {
				t.Fatal("generated metrics", j)
			}
		}
	}
	for _, sets := range v.Stats {
		for i, x := range sets {
			if x[0].N != ncN*ncTail || x[1].N != ncN*16 || x[2].N != ncN*16 {
				t.Fatal("count")
			}
			for _, q := range [2]int{1, 3} {
				sum := x[q]
				sum.add(x[q+1])
				if sum.N != x[0].N || sum.Hits != x[0].Hits || sum.Better != x[0].Better || sum.Worse != x[0].Worse || math.Abs(sum.Bits-x[0].Bits) > 1e-6 {
					t.Fatal("partition")
				}
			}
			for k, z := range x {
				ref := sets[0][k]
				if z.N != ref.N || z.N < 1 || z.Hits < 0 || z.Hits > z.N || z.Better < 0 || z.Worse < 0 || z.Better+z.Worse > z.N ||
					!finite(z.Bits+z.Gain+z.Cost) || z.Bits <= 0 || z.Gain < 0 || z.Cost < 0 || math.Abs(z.Bits+z.Gain-z.Cost-ref.Bits) > 1e-6 {
					t.Fatal("loss", i, k)
				}
				if (i == 0 && (z.Better+z.Worse != 0 || z.Gain+z.Cost != 0)) || (i != 0 && i != 3 && i != 5 && k == 4 && z.Worse != z.N) {
					t.Fatal("unseen target improved", i, k)
				}
			}
		}
	}
	return v
}
func TestPromptCacheCheck(t *testing.T) {
	if os.Getenv("NC_VERIFY") != "1" {
		t.Skip("NC_VERIFY=1")
	}
	t.Chdir("../..")
	m, c, _ := ncWeights(t, "Base", 42)
	seq := ncRows(t, c, "dev")[0]
	raw := pgPredict(m, c, seq)
	opening := seq[:ncPrefix]
	d, mem := ncStart(m, c, opening)
	if d.pos != 31 {
		t.Fatal("time")
	}
	orig := mem
	x := decoder(m, c)
	// Fresh prefixes, no teacher-forced answers in either the decoder
	// states used for the keys or the value labels paired with them.
	for j, s := range opening[:ncCap] {
		if mem[j].id != seq[j+1][0] || ncUnit(x.push(s).x) != mem[j].h {
			t.Fatal("alignment", j)
		}
	}
	cfg := ncChoose(ncGrid())
	for i := range ncTail {
		h, p := ncQuery(d, seq[ncCap+i])
		id := seq[ncPrefix+i][0]
		prob := ncProbabilities(p, 0)
		ref := namesTop(p)
		if math.Abs(-math.Log2(prob[id])-raw.B[i+ncCap]) > 1e-10 || (ref == id) != raw.OK[i+ncCap] {
			t.Fatal("raw", i)
		}
		for _, v := range cfg {
			best, score := mem.answer(h, v, prob, ref, id)
			due := (1-v.Lambda)*prob[id] + v.Lambda*mem.share(h, v.Scale, id)
			if math.Abs(score-due) > 1e-12 || best < 0 {
				t.Fatal("dev mismatch", i)
			}
		}
	}
	if mem != orig {
		t.Fatal("prefix modified")
	}
	text := pgText(c, opening)
	if ncContinue(m, c, opening, ncMix{}, false) != stProduce(m, c, nil, text, ncGen, false) {
		t.Fatal("greedy parity")
	}
	grid := ncGrid()
	if cfg[1] != (ncMix{.01, 0}) || cfg[2] != (ncMix{.01, 4}) {
		t.Fatal("ties")
	}
	grid[1].Bits = 1
	grid[2].Bits = 1
	if slices.Equal(grid, ncGrid()) || ncChoose(grid)[2] != (ncMix{.01, 12}) || ncChoose(grid)[1] != (ncMix{.03, 0}) {
		t.Fatal("selection")
	}
}
