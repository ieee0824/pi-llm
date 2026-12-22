//go:build darwin && cgo && metal

package train

import (
	_ "embed"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

//go:embed testdata/prune_tile.metal
var pgTileSource string

func pgTileKernels(src string) string {
	i, j := strings.Index(src, "OP(linear)"), strings.Index(src, "OP(rms)")
	if i < 0 || j < i {
		panic("unrecognized Metal kernels")
	}
	return src[:i] + pgTileSource + "\n" + src[j:]
}

// Only a test binary explicitly launched with PG_TILE=1 can use these
// shaders. Leave the production compiler and default test builds alone.
func init() {
	if os.Getenv("PG_TILE") == "1" {
		shaders = pgTileKernels(shaders)
	}
}

func pgCheckNumbers(t *testing.T, o, q *optimizer) {
	t.Helper()
	for _, k := range o.m.names {
		a, b := o.m.w[k], q.m.w[k]
		for _, pair := range [][2][]float32{{a.g, b.g}, {a.x, b.x}, {o.first[k], q.first[k]}, {o.second[k], q.second[k]}} {
			for i, v := range pair[0] {
				if math.Float32bits(v) != math.Float32bits(pair[1][i]) {
					t.Fatalf("f=%d step=%d %s[%d] mismatch %.9g %.9g", o.m.f, o.step, k, i, v, pair[1][i])
				}
			}
		}
	}
}

func TestPruneGrowTile(t *testing.T) {
	if os.Getenv("PG_TILE_CHECK") != "1" {
		t.Skip("PG_TILE_CHECK=1")
	}
	if os.Getenv("PG_TILE") != "" {
		t.Fatal("compare both in one process")
	}
	t.Chdir("../..")
	orig := shaders
	defer func() { shaders = orig }()
	a := loopDevice(t)
	shaders = pgTileKernels(orig)
	b := loopDevice(t)
	c := pgCodec(t)
	rng := rand.New(rand.NewPCG(410, 93))
	random := func(bs, n int) [][]symbol {
		out := make([][]symbol, bs)
		for j := range out {
			out[j] = make([]symbol, n+1)
			for i := range out[j] {
				out[j][i] = symbol{256 + rng.IntN(4096), -1, -1, -1}
			}
		}
		return out
	}
	var results strings.Builder
	fmt.Fprintln(&results, "width,repeat,steps,scalar_ms_per_step,tiled_ms_per_step,speedup")
	for _, f := range []int{128, 320, 112, 120, 124, 126, 127, 192, 168, 184, 188, 190, 191, 256, 224, 240, 248, 252, 254, 255} {
		o, q := newOptimizer(pgInit(c, 27, f)), newOptimizer(pgInit(c, 27, f))
		compare := func(g *metalDevice, u *optimizer, col [][]symbol) (metrics, float64) {
			start := time.Now()
			x, e := g.pixelBatch(u.m, c, col, true)
			mustWiki(e)
			mustWiki(u.update(x.n, u.step, .0004, true))
			return x, time.Since(start).Seconds() * 1e3
		}
		for _, col := range [][][]symbol{random(1, 17), random(8, 64)} {
			x, _ := compare(a, o, col)
			y, _ := compare(b, q, col)
			if x != y {
				t.Fatalf("f=%d metrics %+v != %+v", f, x, y)
			}
			pgCheckNumbers(t, o, q)
		}
		fmt.Println("exact forward/backward/optimizer", f)
		if f != 128 && f != 320 {
			continue
		}
		var times [2][]float64
		for rep := range 3 {
			var base, tile float64
			for j := range 4 {
				col := random(8, 64)
				var x, y metrics
				var d1, d2 float64
				if (j+rep)%2 == 0 {
					x, d1 = compare(a, o, col)
					y, d2 = compare(b, q, col)
				} else {
					y, d2 = compare(b, q, col)
					x, d1 = compare(a, o, col)
				}
				if x != y {
					t.Fatalf("different scores %d", f)
				}
				pgCheckNumbers(t, o, q)
				base += d1 / 4
				tile += d2 / 4
			}
			times[0] = append(times[0], base)
			times[1] = append(times[1], tile)
			fmt.Fprintf(&results, "%d,%d,4,%.7f,%.7f,%.6f\n", f, rep+1, base, tile, base/tile)
		}
		slices.Sort(times[0])
		slices.Sort(times[1])
		fmt.Printf("f=%d median %.2f ms vs %.2f ms ratio %.3f\n", f, times[0][1], times[1][1], times[0][1]/times[1][1])
	}
	mustWiki(os.WriteFile(pgRoot+"tile.csv", []byte(results.String()), 0644))
}

// Replay the exact state from before this code was written. No user
// checkpoint is opened for writing and the comparison includes AdamW.
func TestPruneGrowTileReplay(t *testing.T) {
	if os.Getenv("PG_TILE_REPLAY") != "1" {
		t.Skip("PG_TILE_REPLAY=1 PG_TILE=1")
	}
	if os.Getenv("PG_TILE") != "1" {
		t.Fatal("activate the tiled implementation")
	}
	t.Chdir("../..")
	c := pgCodec(t)
	train := pgOrder(pgRead(t, c, "train"), 42)
	s := pgStudy{c: c, g: loopDevice(t), train: train, seed: 42, order: pgOrderHash(train)}
	o, r := s.restore(t, "Target-42", 1024)
	for range 4 {
		s.trainBlock(t, &r, o)
	}
	_, ref := s.restore(t, "Target-42", 2048)
	for i, x := range r.Intervals {
		if x.Train != ref.Intervals[i].Train {
			t.Fatal("different losses", i)
		}
	}
	tmp := t.TempDir() + "/tile.state"
	mustWiki(o.state(tmp, pgIdentity("Target-42", ref), false))
	hash := pgHash(t, tmp)
	want := pgHash(t, pgLogPath("Target-42", 2048)+".state")
	fmt.Printf("reference %s\nreplayed  %s\n", want, hash)
	if hash != want {
		t.Fatal("checkpoint mismatch")
	}
}
