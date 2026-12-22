//go:build sarafm

package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"strings"
	"time"
)

// Preserve the 512 interventions already measured, then fill in the eight
// other widths. Complete layer files double as restart points.
func scan() {
	lib := sources()
	defer lib.close()
	c := calibrator(data("pairs.tsv"))
	start := time.Now()
	check(os.MkdirAll(path("scan"), 0755))
	var out bytes.Buffer
	seed, e := os.ReadFile(path("projection.csv"))
	check(e)
	out.Write(seed)
	t := readProbe()
	for l := 23; l >= 0; l-- {
		file := path("scan", fmt.Sprintf("layer%02d.csv", l))
		raw, e := os.ReadFile(file)
		if e != nil && !os.IsNotExist(e) {
			check(e)
		}
		if len(raw) == 0 {
			var rows bytes.Buffer
			for _, g := range choices {
				if g == 512 {
					continue
				}
				for j, key := range layerKeys(l) {
					over := cache{}
					over.capture(lib[g].w, key)
					w, x, local := c.perturb(l, over)
					kl, nll := c.after(w, l, x)
					ref := t[[2]int{l, g}][j+4]
					require(math.Abs(local-ref) <= 1e-5*max(1, ref), "activation mismatch %d %d %d", l, j, g)
					fmt.Fprintf(&rows, "%d,%d,%d,%.12g,%.12g,%.12g\n", l, j, g, kl, nll, local)
				}
				fmt.Printf("layer=%d width=%d seconds=%.1f\n", l, g, time.Since(start).Seconds())
			}
			raw = rows.Bytes()
			check(os.WriteFile(file+".part", raw, 0644))
			check(os.Rename(file+".part", file))
		}
		require(bytes.Count(raw, []byte("\n")) == 56, "incomplete layer")
		out.Write(raw)
	}
	check(os.WriteFile(path("scan.csv"), out.Bytes(), 0644))
	loadExact()
}

var exact = map[[3]int]float64{}

func loadExact() {
	rows := csvRows(path("scan.csv"))
	require(len(rows) == 168*len(choices), "incomplete projection scan")
	for _, r := range rows {
		k := [3]int{iOf(r[0]), iOf(r[1]), iOf(r[2])}
		exact[k] = fOf(r[3])
	}
	for l := range 24 {
		for j := range 7 {
			for _, g := range choices {
				require(exact[[3]int{l, j, g}] > 0, "missing matrix %d %d %d", l, j, g)
			}
		}
	}
}
func resolve(lib library, t scoreSet, name string, limit int) plan {
	if base, ok := strings.CutPrefix(name, "context-"); ok {
		return contextPlan(lib, resolve(lib, t, base, limit), limit)
	}
	split := strings.HasSuffix(name, "-vocab")
	kind := strings.TrimSuffix(name, "-vocab")
	switch kind {
	case "direct", "smoothed":
		readMatrixProbe()
	case "exact", "blend":
		loadExact()
	}
	return choose(decisions(lib, t, kind, split), limit-lib.overhead())
}
func init() {
	actions["scan"] = func(_ []string) { scan() }
	actions["iso"] = func(names []string) {
		lib := sources()
		defer lib.close()
		t := readProbe()
		for _, name := range names {
			p := resolve(lib, t, name, int(lib[512].bytes))
			require(int64(lib.size(p)) <= lib[512].bytes, "comparison too large")
			publish(lib, "iso-"+name, p)
		}
	}
}
