//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
)

// 1-based character positions in the completion. All zero means no
// qualifying run observed before the end of the window.
type onPoint struct{ Start, Repeat, Finish, Period, Extra int }

func onFirst(text []rune) onPoint {
	end, second, _, p := rnEvent(text)
	if end < 0 {
		return onPoint{}
	}
	extra := 0
	for j := end + 1; j < len(text) && text[j] == text[j-p]; j++ {
		extra++
	}
	return onPoint{second - p + 1, second + 1, end + 1, p, extra}
}
func (p onPoint) before(h int) int {
	if p.Finish == 0 {
		return h
	}
	return min(p.Repeat-1, h)
}
func TestRepSizeFirst(t *testing.T) {
	for _, v := range []struct {
		text string
		want onPoint
		pre  int
	}{
		{"猫は猫は猫", onPoint{}, 5},
		{"猫は猫は猫は", onPoint{1, 3, 6, 2, 0}, 2},
		{"山で猫は猫は猫は猫は犬は", onPoint{3, 5, 8, 2, 2}, 4},
		{"絹。。。。。。。。", onPoint{2, 3, 7, 1, 2}, 2},
		{"その後、その後、その後、空は空は空は", onPoint{1, 5, 12, 4, 0}, 4},
		{strings.Repeat("あいうえおかきくけこさしすせそた", 3), onPoint{1, 17, 48, 16, 0}, 16},
	} {
		a := []rune(v.text)
		p := onFirst(a)
		if p != v.want || p.before(len(a)) != v.pre {
			t.Fatal(v, p)
		}
	}
	p := onFirst([]rune(strings.Repeat("それから", 8)))
	if p.Extra != 20 || p.before(3) != 3 {
		t.Fatal(p)
	}
}

type onCases [2][2][256]onPoint // sampler, horizon, indexed prompt
func onCollect(t *testing.T, name string) {
	data := pgCSV(t, pgRoot+name+"-local.csv", 6)
	hashes := pgCSV(t, pgRoot+name+"-cycles.csv", 10)
	if len(data) != 512 || len(hashes) != 1280 {
		t.Fatal("windows", name)
	}
	var b strings.Builder
	fmt.Fprintln(&b, "source,index,policy,length,first,second,detected,period,continued,prompt_sha256,output_sha256")
	for i, x := range data {
		j, k := i/2, i%2
		s := []rune(x[5])
		if len(s) != 128 || len([]rune(x[4])) != 16 || x[0] != pgDocs[j/128] || qInt(x[1]) != j%128 || x[2] != pgSelectors[k].name {
			t.Fatal("generation", name, i)
		}
		for a, h := range pgHorizons {
			target := hashes[j*5+1+2*k+a]
			v := s[:h]
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(string(v))))
			if !slices.Equal(x[:4], target[:4]) || qInt(target[4]) != h || digest != target[9] {
				t.Fatal("wrong generation", name, i, h)
			}
			r := onFirst(v)
			fmt.Fprintf(&b, "%s,%s,%s,%d,%d,%d,%d,%d,%d,%x,%s\n", x[0], x[1], x[2], h, r.Start, r.Repeat, r.Finish, r.Period, r.Extra, sha256.Sum256([]byte(x[4])), digest)
		}
	}
	mustWiki(os.WriteFile(onRoot+name+"-events.csv", []byte(b.String()), 0644))
}

func onRead(t *testing.T, root, scoreRoot, name string, ref *[256]string) *onCases {
	rows := pgCSV(t, root+name+"-events.csv", 11)
	hashes := pgCSV(t, scoreRoot+name+"-cycles.csv", 10)
	if len(rows) != 1024 || len(hashes) != 1280 {
		t.Fatal("event count", name)
	}
	var out onCases
	for i, x := range rows {
		j, k, a := i/4, i/2%2, i%2
		h := pgHorizons[a]
		if i%4 == 0 && ref[j] == "" {
			ref[j] = x[9]
		}
		if x[0] != pgDocs[j/128] || qInt(x[1]) != j%128 || x[2] != pgSelectors[k].name || qInt(x[3]) != h || len(x[9]) != 64 || x[9] != ref[j] || x[10] != hashes[j*5+1+2*k+a][9] {
			t.Fatal("alignment", name, i)
		}
		p := onPoint{qInt(x[4]), qInt(x[5]), qInt(x[6]), qInt(x[7]), qInt(x[8])}
		if p != (onPoint{}) && (p.Period < 1 || p.Period > 16 || p.Start < 1 || p.Repeat != p.Start+p.Period || p.Finish != p.Start+max(6, 3*p.Period)-1 || p.Extra < 0 || p.Finish+p.Extra > h) {
			t.Fatal("invalid period", name, i, p)
		}
		out[k][a][j] = p
		if a == 1 {
			first := out[k][0][j]
			short := p
			if p.Finish > 48 {
				short = onPoint{}
			} else {
				short.Extra = min(short.Extra, 48-p.Finish)
			}
			if first != short {
				t.Fatal("inconsistent windows", name, i, first, short)
			}
		}
	}
	return &out
}

type onRate struct {
	N, Any, Eligible, Stayed, Pre, First, End, Longer int
	Events                                            []int
	By                                                [129]int
}

func (v *onRate) add(p, long onPoint, h int) {
	v.N++
	v.Pre += p.before(h)
	v.Longer += long.before(h)
	if p.Finish == 0 {
		return
	}
	v.Any++
	v.By[p.Finish]++
	v.First += p.Start
	v.Events = append(v.Events, p.Repeat)
	v.End += p.Finish
	if p.Finish+8 <= h {
		v.Eligible++
		v.Stayed += qBool(p.Extra >= 8)
	}
}
func onAvg(total, n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%.6f", float64(total)/float64(n))
}
func onMedian(x []int) string {
	if len(x) == 0 {
		return ""
	}
	a := slices.Sorted(slices.Values(x))
	return fmt.Sprintf("%.1f", float64(a[(len(a)-1)/2]+a[len(a)/2])/2)
}
func (v *onRate) emit(b pgTables, id string, h int) {
	b.line("runs", "%s,%d,%d,%.5f,%s,%s,%s,%s,%s,%d,%d,%s", id, v.N, v.Any, pgPct(v.Any, v.N), onAvg(v.Pre, v.N), onAvg(v.Longer, v.N), onAvg(v.First, v.Any), onMedian(v.Events), onAvg(v.End, v.Any), v.Eligible, v.Stayed, onAvg(100*v.Stayed, v.Eligible))
	sum := 0
	for i := 1; i <= h; i++ {
		sum += v.By[i]
		b.line("curve", "%s,%d,%d,%d,%.6f", id, i, v.N, sum, pgPct(sum, v.N))
	}
}

// A paired resample draws the same training runs and documents for both
// widths. The corpus maker cycles through the authors in round-robin order.
func onResample(delta [][256]int, authors int) (float64, float64) {
	rng := rand.New(rand.NewPCG(20261221, 7965))
	draws := make([]float64, 2000)
	for z := range draws {
		var ids [256]int
		for i := range 128 {
			ids[i] = rng.IntN(128)
		}
		for a := range authors {
			v := rng.IntN(authors)
			for j := 0; j < 128; j += authors {
				ids[128+j+a] = 128 + j + v
			}
		}
		sum := 0
		for range delta {
			ref := &delta[rng.IntN(len(delta))]
			for _, j := range ids {
				sum += ref[j]
			}
		}
		draws[z] = float64(sum) / float64(256*len(delta))
	}
	slices.Sort(draws)
	return draws[49], draws[1949]
}

func onDirection(means [3]float64, positive, negative int) string {
	switch {
	case means[0] < means[1] && means[1] < means[2] && means[2]-means[0] >= 2 && positive >= 2:
		return "small_earlier"
	case means[0] > means[1] && means[1] > means[2] && means[0]-means[2] >= 2 && negative >= 2:
		return "large_earlier"
	default:
		return "undecided"
	}
}
func TestRepSizeDirection(t *testing.T) {
	for _, v := range []struct {
		m        [3]float64
		pos, neg int
		want     string
	}{
		{[3]float64{21, 22, 23}, 2, 1, "small_earlier"},
		{[3]float64{22, 21, 20}, 0, 3, "large_earlier"},
		{[3]float64{18, 18, 23}, 3, 0, "undecided"},
		{[3]float64{23, 28, 26}, 2, 1, "undecided"},
		{[3]float64{23, 24, 24.9}, 2, 1, "undecided"},
		{[3]float64{20, 22, 24}, 1, 2, "undecided"},
	} {
		if onDirection(v.m, v.pos, v.neg) != v.want {
			t.Fatal(v)
		}
	}
	x := make([][256]int, 3)
	for i := range x {
		for j := range x[i] {
			x[i][j] = 3
		}
	}
	lo, hi := onResample(x, 16)
	if lo != 3 || hi != 3 {
		t.Fatal(lo, hi)
	}
}

// Keep the two sources, selection methods, observation windows and training
// replicates separate. Report an aggregate only for equal-weight sources.
func onCompare(b pgTables, split string, seeds []int, x [3][]*onCases) {
	for k, method := range pgSelectors {
		for a, h := range pgHorizons {
			for group, source := range []string{"Wiki", "Book", "both"} {
				begin, end := 0, 256
				if group < 2 {
					begin = group * 128
					end = begin + 128
				}
				var means [3]float64
				var times [3][]float64
				for i, arm := range onArms {
					var rates []float64
					var pooled onRate
					for j, s := range seeds {
						var r onRate
						for z := begin; z < end; z++ {
							p, long := x[i][j][k][a][z], x[i][j][k][1][z]
							r.add(p, long, h)
							pooled.add(p, long, h)
						}
						id := fmt.Sprintf("%s,%s,%d,%s,%s,%d", split, arm, s, source, method.name, h)
						r.emit(b, id, h)
						times[i] = append(times[i], float64(r.Pre)/float64(r.N))
						rates = append(rates, pgPct(r.Any, r.N))
					}
					mean, sd := pgMeanSD(times[i])
					means[i] = mean
					m, ss := pgMeanSD(rates)
					b.line("overview", "%s,%s,%s,%s,%d,%d,%d,%d,%.6f,%.6f,%.6f,%.6f,%s,%d,%d,%s", split, arm, source, method.name, h, len(seeds), pooled.N, pooled.Any, m, ss, mean, sd, onAvg(pooled.Longer, pooled.N), pooled.Eligible, pooled.Stayed, onAvg(100*pooled.Stayed, pooled.Eligible))
				}
				var gaps []float64
				var deltas [][256]int
				pos, neg := 0, 0
				for j, s := range seeds {
					var delta [256]int
					both, nBoth, same, nSame, greater, less, late, early := 0, 0, 0, 0, 0, 0, 0, 0
					for z := begin; z < end; z++ {
						left, right := x[0][j][k][a][z], x[2][j][k][a][z]
						d := right.before(h) - left.before(h)
						delta[z] = d
						greater += qBool(d > 0)
						less += qBool(d < 0)
						if left.Finish > 0 && right.Finish > 0 {
							nBoth++
							both += d
							late += qBool(d > 0)
							early += qBool(d < 0)
							if left.Period == right.Period {
								nSame++
								same += d
							}
						}
					}
					d := times[2][j] - times[0][j]
					gaps = append(gaps, d)
					pos += qBool(d > 0)
					neg += qBool(d < 0)
					deltas = append(deltas, delta)
					b.line("paired", "%s,%d,%s,%s,%d,%d,%.6f,%d,%d,%d,%d,%s,%d,%d,%d,%s", split, s, source, method.name, h, end-begin, d, greater, less, end-begin-less-greater, nBoth, onAvg(both, nBoth), late, early, nSame, onAvg(same, nSame))
				}
				if len(seeds) == len(pgSeeds) {
					interval := ","
					if group == 2 {
						authors := 16
						if split == "reserve" {
							authors = 8
						}
						lo, hi := onResample(deltas, authors)
						interval = fmt.Sprintf("%.6f,%.6f", lo, hi)
					}
					d, sd := pgMeanSD(gaps)
					b.line("direction", "%s,%s,%s,%d,%.6f,%.6f,%.6f,%.6f,%.6f,%d,%d,%s,%s", split, source, method.name, h, means[0], means[1], means[2], d, sd, pos, neg, interval, onDirection(means, pos, neg))
				}
			}
		}
	}
}
func TestRepSizeSummary(t *testing.T) {
	key := os.Getenv("ONSET_SUMMARY")
	if key == "" {
		t.Skip("ONSET_SUMMARY=all, archive or one seed")
	}
	t.Chdir("../..")
	seeds := pgSeeds
	if key != "archive" && key != "all" {
		n := qInt(key)
		if !slices.Contains(pgSeeds, n) {
			t.Fatal("unknown run")
		}
		seeds = []int{n}
	}
	input := onRoot
	if key == "archive" {
		input = onArchive + "runs/"
	} else {
		mustWiki(os.MkdirAll(onRoot, 0755))
	}
	b := pgTables{}
	b.line("runs", "split,arm,seed,source,policy,length,n,events,event_pct,before_second,before_second_128_lookahead,conditional_mean_first,conditional_median_second,conditional_mean_detected,eligible8,continued8,continued8_pct")
	b.line("overview", "split,arm,source,policy,length,seeds,n,events,mean_event_pct,sd_event_pct,mean_before_second,sd_before_second,before_second_128_lookahead,eligible8,continued8,continued8_pct")
	b.line("curve", "split,arm,seed,source,policy,length,characters,n,events,event_pct")
	b.line("paired", "split,seed,source,policy,length,n,target_minus_small,small_earlier,target_earlier,tied,both_events,both_mean_diff,both_small_earlier,both_target_earlier,both_same_period,both_same_period_diff")
	b.line("direction", "split,source,policy,length,small,medium,target,target_minus_small,sd_diff,small_earlier_runs,target_earlier_runs,exploratory_low,exploratory_high,ordering")
	b.line("prediction", "split,arm,seed,width,params,labels,cpu_bpc,cpu_acc_pct,metal_bpc,metal_acc_pct,max_bit_difference,hit_disagreements,loss_flags,sha256")
	for _, split := range []string{"test", "reserve"} {
		var ref [256]string
		var x [3][]*onCases
		orders := map[int]string{}
		for i, arm := range onArms {
			width := [3]int{128, midWidth, 320}[i]
			scoreRoot := pgRoot
			if key == "archive" {
				scoreRoot = pgArchive + "runs/"
				if arm == "Medium" {
					scoreRoot = input
				}
			}
			for _, s := range seeds {
				name := pgName(arm, s)
				var run pgLog
				pgJSON(scoreRoot+name+"-progress.json", &run)
				if i == 0 {
					orders[s] = run.Order
				}
				if run.Name != name || run.Seed != s || run.Step != pgSteps || run.F != width || run.Order != orders[s] || len(run.Intervals) != 48 || len(run.Changes) != 0 {
					t.Fatal("training", name)
				}
				for j, v := range run.Intervals {
					if v.Width != width || v.Params != 538692+1440*width || v.Stop != 256*(j+1) || v.LR != pgLR(v.Stop) || v.Train.N != 512*256 {
						t.Fatal("optimization", name)
					}
				}
				if split == "reserve" {
					name += "-reserve"
				}
				var r pgResult
				pgJSON(scoreRoot+name+"-final.json", &r)
				if r.Name != name || r.ModelSHA != run.WeightHash || len(r.ModelSHA) != 64 {
					t.Fatal("weight", name)
				}
				pgCrossCheck(t, scoreRoot, r, pgQuantity(split))
				if key != "archive" {
					onCollect(t, name)
				}
				x[i] = append(x[i], onRead(t, input, scoreRoot, name, &ref))
				p := r.Parity
				b.line("prediction", "%s,%s,%d,%d,%d,%d,%.8f,%.8f,%.8f,%.8f,%.8g,%d,%d,%s", split, arm, s, width, 538692+1440*width, p.N, r.CPU.bpc(), pgPct(r.CPU[0].Hits+r.CPU[1].Hits, p.N), r.Metal.bpc(), pgPct(r.Metal[0].Hits+r.Metal[1].Hits, p.N), p.Max, p.Classification, p.Large, r.ModelSHA)
			}
		}
		onCompare(b, split, seeds, x)
		if len(seeds) == len(pgSeeds) {
			if b["history"] == nil {
				b.line("history", "split,arm,seed,policy,length,n,events,mean_before_second,sd_before_second,minus_target,sd_minus_target,eligible8,continued8")
			}
			onHistory(t, b, split, input, &ref, x[2])
		}
	}
	if key == "archive" {
		for name, table := range b {
			data, e := os.ReadFile(onArchive + name + ".csv")
			mustWiki(e)
			if string(data) != table.String() {
				t.Fatal("table mismatch", name)
			}
		}
	} else {
		b.save(onRoot + "tables/")
	}
	for _, file := range []string{"overview", "direction"} {
		for i, line := range strings.Split(b[file].String(), "\n") {
			if i == 0 || strings.Contains(line, ",both,greedy,48,") {
				fmt.Println(line)
			}
		}
	}
}

// These histories all end at the same size. Their earlier widths differ.
// Score them separately so they cannot influence the three-size ordering.
func onHistory(t *testing.T, b pgTables, split, root string, ref *[256]string, targets []*onCases) {
	for _, arm := range []string{"Target", "Grow", "PruneGrow", "Random"} {
		var data []*onCases
		for i, seed := range pgSeeds {
			if arm == "Target" {
				data = append(data, targets[i])
				continue
			}
			id := pgName(arm, seed)
			if split == "reserve" {
				id += "-reserve"
			}
			src := pgArchive + "runs/"
			if root == onRoot {
				src = pgRoot
				onCollect(t, id)
			}
			data = append(data, onRead(t, root, src, id, ref))
		}
		for k, method := range pgSelectors {
			for a, h := range pgHorizons {
				var pre, diff []float64
				var pooled onRate
				for i, c := range data {
					var v onRate
					baseline := 0
					for j, p := range c[k][a] {
						v.add(p, c[k][1][j], h)
						pooled.add(p, c[k][1][j], h)
						baseline += targets[i][k][a][j].before(h)
					}
					x := float64(v.Pre) / float64(v.N)
					d := float64(v.Pre-baseline) / float64(v.N)
					pre = append(pre, x)
					diff = append(diff, d)
					b.line("history", "%s,%s,%d,%s,%d,%d,%d,%.6f,,%.6f,,%d,%d", split, arm, pgSeeds[i], method.name, h, v.N, v.Any, x, d, v.Eligible, v.Stayed)
				}
				m, sd := pgMeanSD(pre)
				d, ds := pgMeanSD(diff)
				b.line("history", "%s,%s,all,%s,%d,%d,%d,%.6f,%.6f,%.6f,%.6f,%d,%d", split, arm, method.name, h, pooled.N, pooled.Any, m, sd, d, ds, pooled.Eligible, pooled.Stayed)
			}
		}
	}
}

// Independent reference for first occurrence. Compare complete blocks,
// then order by the time at which each block can be confirmed.
func onByBlocks(a []rune) onPoint {
	var out onPoint
	for p := 1; p <= 16; p++ {
		total := max(6, p*3)
		for start := 0; start+total <= len(a); start++ {
			end := start + total
			if !slices.Equal(a[start:end-p], a[start+p:end]) {
				continue
			}
			if out.Finish == 0 || end < out.Finish {
				for end < len(a) && a[end] == a[start+(end-start)%p] {
					end++
				}
				out = onPoint{start + 1, start + p + 1, start + total, p, end - start - total}
			}
			break
		}
	}
	return out
}

func TestRepSizeVerify(t *testing.T) {
	key := os.Getenv("ONSET_VERIFY")
	if key == "" {
		t.Skip("ONSET_VERIFY=Target-42 or all")
	}
	t.Chdir("../..")
	var names []string
	for _, s := range pgSeeds {
		for _, a := range append(slices.Clone(pgArms), "Medium") {
			base := pgName(a, s)
			if key == "all" || key == base {
				names = append(names, base, base+"-reserve")
			}
		}
	}
	if len(names) == 0 {
		t.Fatal(key)
	}
	fmt.Println("model,policy,length,n,any,before_second,observed_median_second,eligible8,continued8")
	for _, name := range names {
		rows := pgCSV(t, pgRoot+name+"-local.csv", 6)
		if len(rows) != 512 {
			t.Fatal(name)
		}
		for k, method := range pgSelectors {
			for _, h := range pgHorizons {
				var v onRate
				for i := k; i < len(rows); i += 2 {
					text := []rune(rows[i][5])[:h]
					p := onByBlocks(text)
					if p != onFirst(text) || rows[i][2] != method.name {
						t.Fatal(name, i, h, p, onFirst(text))
					}
					v.add(p, p, h)
				}
				fmt.Printf("%s,%s,%d,%d,%d,%s,%s,%d,%d\n", name, method.name, h, v.N, v.Any, onAvg(v.Pre, v.N), onMedian(v.Events), v.Eligible, v.Stayed)
			}
		}
	}
}
