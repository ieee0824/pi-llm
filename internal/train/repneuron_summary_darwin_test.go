//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// The archived files contain scores, counts, and digests, never the corpus.
// Recompute both the marginal rates and the paired changes from those rows.
func rnTotals(t *testing.T, path string, normal [][]string, name string) rnOutcome {
	rows := pgCSV(t, path+name+"-scores.csv", 10)
	if len(rows) != 256 || len(normal) != 256 {
		t.Fatal("incomplete", path, name)
	}
	var v rnOutcome
	for i, x := range rows {
		a, p, extent, dup, first := qInt(x[2]), qInt(x[3]), qInt(x[4]), qInt(x[5]), qInt(x[6])
		if x[0] != pgDocs[i/128] || qInt(x[1]) != i%128 || len(x[9]) != 64 || (x[9] == normal[i][9]) != (first < 0) || first < -1 || first >= rnLength {
			t.Fatal("alignment", path, name, i)
		}
		if a < 0 || a > 1 || p < 0 || p > 16 || p > 0 && (a == 0 || extent < max(6, 3*p)) || (p == 0) != (extent == 0) || extent > rnLength || dup < 0 || dup > rnLength-3 {
			t.Fatal("cycle", x)
		}
		before := qInt(normal[i][3]) > 0
		v.N++
		v.Any += a
		v.Terminal += qBool(p > 0)
		v.Single += qBool(p == 1)
		v.Dup4 += dup
		v.Resolved += qBool(before && p == 0)
		v.Induced += qBool(!before && p > 0)
		v.Bits += qFloat(x[7])
		v.Hits += qInt(x[8])
	}
	return v
}

// Confirm that the saved summary agrees with each intervention, including
// negative effects. CSV values have already been rounded to ten decimals.
func rnCheckIntervention(t *testing.T, path string, patch bool) [][]string {
	file, ncols, nraw := "one", 10, 6
	if patch {
		file, ncols, nraw = "patch", 16, 11
	}
	rows := pgCSV(t, path+file+".csv", ncols)
	details := pgCSV(t, path+file+"-detail.csv", nraw)
	effects := map[string]rnEffect{}
	seen := map[string]bool{}
	for _, v := range details {
		k, row := v[0]+":"+v[3], v[1]
		if patch {
			k, row = v[6], v[0]+v[1]
		}
		id := k + "-" + row
		if seen[id] {
			t.Fatal("duplicate decision", path, k, row)
		}
		seen[id] = true
		value := qFloat(v[nraw-2])
		c := effects[k]
		c.sum += value
		c.n++
		c.raised += qBool(value > 0)
		c.changed += qInt(v[nraw-1])
		effects[k] = c
	}
	if len(rows) != len(effects) || len(rows) != map[bool]int{true: 12, false: 24}[patch] {
		t.Fatal("missing masks", path, file)
	}
	for _, x := range rows {
		k, n, avg, up, changed := x[0]+":"+x[1], 5, 6, 8, 9
		if patch {
			k, n, avg, up, changed = x[1], 7, 12, 13, 14
		}
		v := effects[k]
		if v.n != qInt(x[n]) || v.n == 0 || math.Abs(v.sum/float64(v.n)-qFloat(x[avg])) > 1e-8 || v.raised != qInt(x[up]) || v.changed != qInt(x[changed]) {
			t.Fatal("one-step effect", path, k, v, x)
		}
		delete(effects, k)
	}
	return rows
}

// Follow a final physical channel back through the packed survivor lists.
// Step zero means that channel was part of the initial 128-wide model.
func rnOrigin(t *testing.T, run pgLog, layer, col int) (int, int) {
	t.Helper()
	for i := len(run.Changes) - 1; i >= 0; i-- {
		v := run.Changes[i]
		if col < 0 || col >= v.After {
			t.Fatal("channel out of bounds", run.Name, i, col)
		}
		switch v.Operation {
		case "grow":
			if col >= v.Before {
				return v.Step, col
			}
		case "prune":
			col = v.Rank.keep(v.Before - v.After)[layer][col]
		default:
			t.Fatal("unknown operation")
		}
	}
	if col >= 128 {
		t.Fatal("invalid original channel", col)
	}
	return 0, col
}

func TestRepNeuronOrigin(t *testing.T) {
	var ranks pgIndices
	for layer := range ranks {
		ranks[layer] = []int{0, 2, 1, 3}
	}
	log := pgLog{Changes: []pgChange{
		{Operation: "grow", Before: 2, After: 4, Step: 3},
		{Operation: "prune", Before: 4, After: 2, Rank: ranks, Step: 5},
		{Operation: "grow", Before: 2, After: 4, Step: 6},
	}}
	for col, want := range [][2]int{{0, 1}, {3, 3}, {6, 2}, {6, 3}} {
		s, c := rnOrigin(t, log, 2, col)
		if s != want[0] || c != want[1] {
			t.Fatal(col, s, c, want)
		}
	}
}

func rnTabulate(t *testing.T, b pgTables, root, arm string) {
	logRoot := pgRoot
	if root == rnArchive {
		logRoot = pgArchive + "runs/"
	}
	var run pgLog
	pgJSON(logRoot+arm+"-progress.json", &run)
	if run.Name != arm || run.F != 320 || run.Step != pgSteps || len(run.WeightHash) != 64 {
		t.Fatal("wrong source", arm)
	}
	path := root + arm + "-"
	normal := pgCSV(t, path+"normal-scores.csv", 10)
	totals := map[string]rnOutcome{}
	for _, x := range pgCSV(t, path+"effects.csv", 13) {
		k := x[0]
		v := rnTotals(t, path, normal, k)
		if line := rnSummaryString(k, v); line != strings.Join(x, ",") {
			t.Fatal("free intervention", path, line, x)
		}
		totals[k] = v
		b.line("effects", "%s,%s", arm, strings.Join(x, ","))
	}
	if len(totals) != 9 {
		t.Fatal("missing conditions", path)
	}
	origin := totals["normal"]
	one := rnCheckIntervention(t, path, false)
	patches := rnCheckIntervention(t, path, true)
	selected := pgCSV(t, path+"selected.csv", 13)
	if len(selected) != 2*rnK {
		t.Fatal("missing candidates")
	}
	for i, g := range rnTypes {
		reproduced, strong, forward, both := 0, 0, 0, 0
		combined := one[i*12]
		if combined[0] != g || combined[1] != g {
			t.Fatal(combined)
		}
		for j := range rnK {
			site, u := selected[i*rnK+j], one[i*12+4+j]
			if site[0] != g || qInt(site[1]) != j+1 || u[0] != g || u[1] != fmt.Sprintf("rank%d", j+1) || !slices.Equal(site[2:5], u[2:5]) || site[7] != u[5] {
				t.Fatal("site mismatch", arm, site, u)
			}
			n := qInt(site[7])
			ok := n >= 64 && qFloat(site[11]) >= .25 && qInt(site[10])*5 >= n*3
			if fmt.Sprint(ok) != site[12] {
				t.Fatal("criterion", site)
			}
			reproduced += qBool(ok)
			other := make([]string, 8)
			if i == 1 {
				q := patches[4+j]
				if q[0] != arm || q[1] != u[1] || !slices.Equal(q[2:5], u[2:5]) {
					t.Fatal("patch mismatch", q, site)
				}
				other = append([]string{q[7]}, q[9:]...)
				matched := qInt(q[7]) >= 64 && qFloat(q[10]) >= .25 && qInt(q[9])*5 >= qInt(q[7])*3
				effect := qFloat(q[12]) >= .01 && qInt(q[13])*5 >= qInt(q[7])*3
				if fmt.Sprint(matched) != q[11] || fmt.Sprint(effect) != q[15] {
					t.Fatal("patch criterion", q)
				}
				strong += qBool(matched)
				forward += qBool(effect)
				both += qBool(matched && effect)
			}
			step, col := rnOrigin(t, run, qInt(site[3]), qInt(site[4]))
			b.line("sites", "%s,%s,%s,%s,%d,%d,%s", arm, strings.Join(site, ","), strings.Join(u[6:], ","), strings.Join(other, ","), step, col, run.WeightHash)
		}
		v := totals[g]
		var random int
		for j := 1; j <= 3; j++ {
			r := totals[fmt.Sprintf("%s_random%d", g, j)]
			if r.N != 256 {
				t.Fatal("control", arm, g, j)
			}
			random += r.Terminal
		}
		base := pgPct(origin.Terminal, origin.N)
		randPct := pgPct(random, 3*v.N)
		rate := pgPct(v.Terminal, v.N)
		delta := (v.Bits - origin.Bits) / float64(v.N*rnLength)
		passed := rate <= base-5 && rate <= randPct-5 && delta <= .03
		if origin.N != 256 || v.N != 256 || v.Terminal != origin.Terminal-v.Resolved+v.Induced {
			t.Fatal("paired counts", arm, g)
		}
		b.line("overview", "%s,%s,%s,%d,%s,%s,%d,%d,%d,%d,%d,%d,%.7f,%.7f,%.7f,%.7f,%.7f,%.8f,%t", arm, g, combined[5], reproduced, combined[6], combined[9], v.N, origin.Terminal, v.Terminal, v.Resolved, v.Induced, random, base, rate, randPct, rate-base, rate-randPct, delta, passed)
		if i == 1 {
			a := patches[0]
			if a[1] != g {
				t.Fatal("joint", a)
			}
			b.line("patching", "%s,%s,%s,%s,%d,%d,%d,%s,%s,%s,%s,%s", arm, a[5], a[6], a[7], strong, forward, both, a[8], a[12], a[13], a[14], a[15])
		}
	}
}

func TestRepNeuronSummary(t *testing.T) {
	key := os.Getenv("NEURON_SUMMARY")
	root := rnRoot
	if key == "" {
		t.Skip("NEURON_SUMMARY=all or archive")
	}
	t.Chdir("../..")
	if key == "archive" {
		root = rnArchive
	}
	b := pgTables{}
	b.line("effects", "model,mask,n,any,terminal,single,terminal_pct,resolved,induced,dup4_pct,hits,targets,accuracy_pct,bpc")
	b.line("sites", "model,group,rank,pass,layer,channel,find_n,find_d,confirm_n,mean_abs_active,mean_abs_reference,increased,confirm_d,reproduced,zero_delta_bits,zero_sd,zero_less_likely,zero_changed,eligible,higher_response,patch_d,activation_criterion,patch_delta_bits,patch_less_likely,patch_changed,patch_criterion,added_after_step,channel_at_creation,weights_sha256")
	b.line("overview", "model,group,matched,reproduced_of_8,zero_delta_bits,zero_changed,prompts,normal,treated,resolved,induced,random_sum_of_three,normal_pct,treated_pct,random_pct,vs_normal_pp,vs_random_pp,delta_bpc,suppression_criterion")
	b.line("patching", "model,prompts,observed,eligible,activation_of_8,effect_of_8,both_of_8,control_minus_base_bits,joint_delta_bits,less_likely,changed,patch_criterion")
	for _, s := range pgSeeds {
		if key == "all" || key == "archive" || key == fmt.Sprint(s) {
			rnTabulate(t, b, root, pgName("PruneGrow", s))
		}
	}
	if strings.Count(b["overview"].String(), "\n") < 3 {
		t.Fatal("no selected model", key)
	}
	if key == "archive" {
		for name, table := range b {
			data, e := os.ReadFile(root + name + ".csv")
			mustWiki(e)
			if table.String() != string(data) {
				t.Fatal("archived table", name)
			}
		}
	} else {
		b.save(rnRoot + "tables/")
	}
	fmt.Print(b["overview"].String(), b["patching"].String())
}
