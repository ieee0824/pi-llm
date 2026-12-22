//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
)

type results struct {
	name      string
	size, rss int64
	all       obsCount
	per       []obsCount
}

func avg(m obsCount) float64 { return m.nll / float64(m.n) }
func div(m obsCount) float64 { return m.kl / float64(m.n) }
func loadResults(split, name string) results {
	f := modelFor(name).file
	st, e := f.Stat()
	check(e)
	check(f.Close())
	r := results{name: name, size: st.Size()}
	b, e := os.ReadFile(path(split, name+".log"))
	check(e)
	for _, s := range strings.Fields(string(b)) {
		if value, ok := strings.CutPrefix(s, "max_rss_bytes="); ok {
			r.rss = int64(iOf(value))
		}
	}
	require(r.rss > 0, "no peak RSS")
	rows := csvRows(path(split, name+".csv"))
	for i, row := range rows {
		require(i == iOf(row[0]), "unordered or missing question")
		n := iOf(row[1])
		x := obsCount{n: n, correct: iOf(row[4]), agree: iOf(row[5]), nll: fOf(row[2]) * float64(n), kl: fOf(row[3]) * float64(n)}
		if i == 0 {
			require(n > 0, "no examples")
			continue
		}
		r.per = append(r.per, x)
		r.all.add(x)
	}
	require(iOf(rows[0][1]) == r.all.n && iOf(rows[0][4]) == r.all.correct && iOf(rows[0][5]) == r.all.agree &&
		math.Abs(avg(r.all)-fOf(rows[0][2])) < 1e-9 && math.Abs(div(r.all)-fOf(rows[0][3])) < 1e-9, "aggregate mismatch %s", name)
	if split == "dev" {
		require(len(r.per) == 40 && r.all.n == 410, "dev size")
	} else {
		require(len(r.per) == 100 && r.all.n == 7904, "test size")
	}
	return r
}
func coef(base, teacher, candidate float64) float64 {
	if base <= teacher {
		return math.NaN()
	}
	return 100 * (base - candidate) / (base - teacher)
}
func quantile(a []float64, f float64) float64 {
	if len(a) == 0 {
		return math.NaN()
	}
	t := float64(len(a)-1) * f
	i := int(t)
	return a[i] + (t-float64(i))*(a[min(i+1, len(a)-1)]-a[i])
}
func percentiles(x []float64) (float64, float64) {
	slices.Sort(x)
	return quantile(x, .025), quantile(x, .975)
}

type paired struct {
	wins, ties, losses             int
	nll, kl, corr, agree, recovery []float64
}

func comparePairs(a, b, base, ref results, n int) paired {
	// Positive changes favor b. Use the same question resamples for every
	// condition; token counts are recomputed within each bootstrap draw.
	rng := rand.New(rand.NewPCG(20261222, 42))
	var out paired
	for i, x := range a.per {
		y := b.per[i]
		require(x.n == y.n && x.n == base.per[i].n && x.n == ref.per[i].n, "mismatched questions")
		switch {
		case x.nll > y.nll:
			out.wins++
		case x.nll < y.nll:
			out.losses++
		default:
			out.ties++
		}
	}
	for range n {
		var x, y obsCount
		initial, target := 0., 0.
		for range a.per {
			k := rng.IntN(len(a.per))
			x.add(a.per[k])
			y.add(b.per[k])
			initial += base.per[k].nll
			target += ref.per[k].nll
		}
		out.nll = append(out.nll, avg(x)-avg(y))
		out.kl = append(out.kl, div(x)-div(y))
		out.corr = append(out.corr, 100*float64(y.correct-x.correct)/float64(x.n))
		out.agree = append(out.agree, 100*float64(y.agree-x.agree)/float64(x.n))
		if initial > target {
			out.recovery = append(out.recovery, coef(initial, target, y.nll))
		}
	}
	return out
}

func report(args []string) {
	require(len(args) > 2, "report <split> <names...>")
	split := args[0]
	names := args[1:]
	r := map[string]results{}
	for _, name := range names {
		r[name] = loadResults(split, name)
	}
	require(r["bf16"].size > 0 && r["g512"].size > 0, "missing baselines")
	var summary, ci bytes.Buffer
	fmt.Fprintln(&summary, "model,bytes,questions,targets,nll,delta_from_bf16,ppl,kl,correct,correct_pct,agree,agree_pct,recovery_pct,rss_bytes")
	fmt.Fprintln(&ci, "baseline,candidate,wins,ties,losses,nll_improvement,nll_p025,nll_p975,kl_improvement,kl_p025,kl_p975,accuracy_gain_pp,accuracy_p025,accuracy_p975,agreement_gain_pp,agreement_p025,agreement_p975,recovery_p025,recovery_p975,valid_recovery_draws")
	for _, name := range names {
		y := r[name]
		m := y.all
		ratio := coef(avg(r["g512"].all), avg(r["bf16"].all), avg(m))
		fmt.Fprintf(&summary, "%s,%d,%d,%d,%.10f,%.10f,%.6f,%.10f,%d,%.6f,%d,%.6f,%.6f,%d\n", name, y.size, len(y.per), m.n, avg(m), avg(m)-avg(r["bf16"].all), math.Exp(avg(m)), div(m), m.correct, 100*float64(m.correct)/float64(m.n), m.agree, 100*float64(m.agree)/float64(m.n), ratio, y.rss)
		if split != "test" {
			continue
		}
		for _, other := range []string{"bf16", "g512", "g448", "g256", "control", "block", "block-vocab"} {
			x, ok := r[other]
			if !ok || name == other {
				continue
			}
			v := comparePairs(x, y, r["g512"], r["bf16"], 10000)
			l, h := percentiles(v.nll)
			kl, kh := percentiles(v.kl)
			cl, ch := percentiles(v.corr)
			al, ah := percentiles(v.agree)
			rl, rh := percentiles(v.recovery)
			fmt.Fprintf(&ci, "%s,%s,%d,%d,%d,%.10f,%.10f,%.10f,%.10f,%.10f,%.10f,%.6f,%.6f,%.6f,%.6f,%.6f,%.6f,%.6f,%.6f,%d\n",
				other, name, v.wins, v.ties, v.losses, avg(x.all)-avg(y.all), l, h, div(x.all)-div(y.all), kl, kh,
				100*float64(m.correct-x.all.correct)/float64(m.n), cl, ch, 100*float64(m.agree-x.all.agree)/float64(m.n), al, ah, rl, rh, len(v.recovery))
		}
	}
	check(os.WriteFile(path(split, "summary.csv"), summary.Bytes(), 0644))
	if split == "test" {
		check(os.WriteFile(path(split, "intervals.csv"), ci.Bytes(), 0644))
	}
	fmt.Print(summary.String())
}
func selectPlans(args []string) {
	require(len(args) > 0, "select <eligible mixed names>")
	var winner, matrix, diagnostic results
	for _, name := range args {
		x := loadResults("dev", name)
		require(x.size <= budget && name != "control" && name != "weight", "ineligible")
		if winner.name == "" || div(x.all) < div(winner.all) {
			winner = x
		}
		if diagnostic.name == "" || avg(x.all) < avg(diagnostic.all) {
			diagnostic = x
		}
		if name != "block" && !strings.HasSuffix(name, "-vocab") && (matrix.name == "" || div(x.all) < div(matrix.all)) {
			matrix = x
		}
	}
	require(matrix.name != "", "no matrix plan")
	msg := fmt.Sprintf("winner=%s\nmatrix=%s\ndiagnostic=%s\n", winner.name, matrix.name, diagnostic.name)
	fmt.Print(msg)
	check(os.WriteFile(path("selection.txt"), []byte(msg), 0644))
}

// The readers consume the header during open. Always hash the complete
// file regardless of the caller's current file position.
func completeDigest(f *os.File) (int64, string) {
	stat, err := f.Stat()
	check(err)
	h := sha256.New()
	n, e := io.Copy(h, io.NewSectionReader(f, 0, stat.Size()))
	check(e)
	require(n == stat.Size(), "short file digest %s", f.Name())
	return n, fmt.Sprintf("%x", h.Sum(nil))
}
func manifestRows(args []string) []byte {
	var b bytes.Buffer
	fmt.Fprintln(&b, "name,bytes,sha256")
	for _, name := range args {
		f := modelFor(name).file
		n, sum := completeDigest(f)
		check(f.Close())
		fmt.Fprintf(&b, "%s,%d,%s\n", name, n, sum)
	}
	return b.Bytes()
}
func manifest(args []string) {
	check(os.WriteFile(path("manifest.csv"), manifestRows(args), 0644))
}
func verifyManifest(_ []string) {
	file := path("manifest.csv")
	old, e := os.ReadFile(file)
	check(e)
	var names []string
	for _, r := range csvRows(file) {
		names = append(names, r[0])
	}
	require(len(names) > 0 && bytes.Equal(old, manifestRows(names)), "archive changed")
	fmt.Printf("verified_full_files=%d\n", len(names))
}
func init() {
	actions["report"] = report
	actions["select"] = selectPlans
	actions["manifest"] = manifest
	actions["verify-manifest"] = verifyManifest
}
