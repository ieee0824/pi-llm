//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

// For the first detected run, compare states AFTER the same phase of two
// consecutive cycles. Controls keep offsets from greedy, even if they have
// no repeated words. Tests without a run have no defined period.
func spaceRevisit(b pgTables, name string, i int, s *spaceTrace) {
	r := s.Example.Repeat
	if r.Period == 0 {
		return
	}
	p, start := r.Period, r.Start-1
	for j, kind := range []string{"original", "greedy", "top20"} {
		var a [2]float64
		for round := range a {
			for h := 1; h <= p; h++ {
				v := start + h + round*p
				a[round] += spaceCos(s.H[j][v], s.H[j][v+p]) / float64(p)
			}
		}
		// Additional within-text diagnostic, independent of the event's time:
		// the last observed character matches but the entire p-gram does not.
		var sim float64
		var n int
		chars := s.Text[j]
		for k := 2 * p; k <= spaceSteps; k++ {
			if chars[k-1] == chars[k-p-1] && !slices.Equal(chars[k-p:k], chars[k-2*p:k-p]) {
				sim += spaceCos(s.H[j][k], s.H[j][k-p])
				n++
			}
		}
		b.line(name+"-return", "%s,%s,%d,%s,%d,%d,%.10f,%.10f,%d,%.10f", name, pgDocs[i/128], i%128, kind, r.Start, p, a[0], a[1], n, sim)
	}
}

func spaceClouds(t *testing.T, a *spaceFile, m *model, c pixelCodec, records []*spaceTrace) {
	train := pgRead(t, c, "train")
	for l, w := range phraseList[:2] {
		v := spaceCloud{Word: w}
		word := c.encode(w)
		for doc, set := range train {
			for i, seq := range set {
				for j := 0; j+len(word) < len(seq); j++ {
					if seq[j] != word[0] || !slices.Equal(seq[j:j+len(word)], word) {
						continue
					}
					d := decoder(m, c)
					var h []float32
					for _, z := range seq[:j+len(word)] {
						h = d.push(z).x
					}
					v.Samples = append(v.Samples, spaceDescribe(m, c, pgDocs[doc], i, j, seq, h))
					v.rows = append(v.rows, h)
				}
			}
		}
		n := len(v.Samples)
		if n != []int{125, 473}[l] {
			t.Fatal("contexts", w, n)
		}
		for _, s := range records {
			v.Samples = append(v.Samples, s.Hits[l]...)
			v.rows = append(v.rows, s.States[l]...)
		}
		v.Projection = spaceProject(v.rows)
		v.rows = nil
		a.Clouds = append(a.Clouds, v)
		fmt.Println(a.Model, w, "training", n, "greedy", len(v.Samples)-n)
	}
	// Independently replayed teacher-forced probes are available for Target.
	if a.Model == "Target-42" {
		checked := 0
		ref := pgCSV(t, sbFolder+a.Model+"-contexts.csv", 10)
		for doc, src := range pgDocs {
			for _, v := range a.Clouds {
				for _, p := range v.Samples {
					if p.Source != src {
						continue
					}
					r := ref[checked]
					if r[0] != pgDocs[doc] || qInt(r[1]) != p.Row || r[2] != v.Word || qInt(r[3]) != p.Offset || qInt(r[5]) != qBool(c.letters[p.Choice.Actual] == 'そ') || qInt(r[6]) != qBool(c.letters[p.Choice.Top[0]] == 'そ') || math.Abs(qFloat(r[7])-p.So) > 1e-10 {
						t.Fatal("mismatched teacher", checked)
					}
					checked++
				}
			}
		}
		if checked != len(ref) {
			t.Fatal("teacher count")
		}
		fmt.Println("teacher predictions verified", checked)
	}
}

func TestRepSpaceExtract(t *testing.T) {
	for _, name := range spaceSetup(t, "SPACE_EXTRACT") {
		m, c, l := pgChecked(t, name)
		rows := pgRead(t, c, "test")
		raw := pgCSV(t, pgRoot+name+"-local.csv", 6)
		hashes := pgCSV(t, pgRoot+name+"-cycles.csv", 10)
		full := l.Seed == 42
		records := make([]*spaceTrace, 256)
		fmt.Println("extracting", name, "atlas", full)
		pgParallel(len(records), func(i int) {
			records[i] = spaceRecord(m, c, rows, raw, hashes, i, full)
		})
		b := pgTables{}
		b.line(name+"-return", "model,source,row,policy,start,period,first_second,second_third,match_count,match_sum")
		for i, s := range records {
			spaceRevisit(b, name, i, s)
		}
		fmt.Println("replayed", len(records), "x 3", name)
		if full {
			a := spaceBase(m, c, name, l.WeightHash)
			for _, i := range spaceCases {
				a.Cases = append(a.Cases, records[i].Example)
			}
			spaceClouds(t, &a, m, c, records)
			spaceSave(a, spaceBuild+name+".json")
		}
		if l.WeightHash != pgHash(t, pgRoot+name+".safetensors") {
			t.Fatal("model changed")
		}
		b.save(spaceBuild)
		fmt.Println("completed", name)
	}
}

func spaceAggregate(t *testing.T, b pgTables, dir, name string) {
	raw := pgCSV(t, dir+name+"-return.csv", 10)
	if len(raw)%3 != 0 {
		t.Fatal("missing policies")
	}
	// The archived event detector ran independently of state extraction.
	if dir == spaceDir+"runs/" {
		e := pgCSV(t, onArchive+"runs/"+name+"-events.csv", 11)
		n := 0
		for _, p := range e {
			if p[2] != "greedy" || p[3] != "48" || p[6] == "0" {
				continue
			}
			if n >= len(raw) || !slices.Equal(raw[n][1:3], p[:2]) || raw[n][4] != p[4] || raw[n][5] != p[7] {
				t.Fatal("different first cycle", name, p[:9])
			}
			n += 3
		}
		if len(e) != 1024 || n != len(raw) {
			t.Fatal("unexpected number of events", name, n, len(raw))
		}
	}
	var before, after, control [3]float64
	var both, count [3]int
	var win, previous int
	for i := 0; i < len(raw); i += 3 {
		r := raw[i]
		idx := slices.Index(pgDocs[:], r[1])*128 + qInt(r[2])
		if idx < 0 || idx >= 256 || idx%128 != qInt(r[2]) || i > 0 && idx <= previous || qInt(r[4]) < 1 || qInt(r[5]) < 1 || qInt(r[4])+max(6, 3*qInt(r[5]))-1 > spaceSteps {
			t.Fatal("event bounds", r)
		}
		previous = idx
		var cur [3]float64
		for j, key := range []string{"original", "greedy", "top20"} {
			x := raw[i+j]
			if x[0] != name || !slices.Equal(r[:3], x[:3]) || x[3] != key || !slices.Equal(r[4:6], x[4:6]) {
				t.Fatal("alignment", name, i)
			}
			a, d, n, sm := qFloat(x[6]), qFloat(x[7]), qInt(x[8]), qFloat(x[9])
			if !finite(a+d+sm) || math.Abs(a) > 1 || math.Abs(d) > 1 || n < 0 || n > 48 || math.Abs(sm) > float64(n) {
				t.Fatal("cosines", x)
			}
			before[j] += a
			after[j] += d
			cur[j] = d
			if n > 0 {
				both[j]++
				count[j] += n
				control[j] += sm / float64(n)
			}
		}
		if cur[1] > max(cur[0], cur[2]) {
			win++
		}
	}
	n := len(raw) / 3
	for j, kind := range []string{"original", "greedy", "top20"} {
		b.line("revisit", "%s,%s,%d,%.9f,%.9f,%d,%d,%.9f,%d", name, kind, n, before[j]/float64(n), after[j]/float64(n), both[j], count[j], control[j]/float64(max(1, both[j])), win)
	}
}
func TestRepSpaceSummary(t *testing.T) {
	key := os.Getenv("SPACE_SUMMARY")
	if key == "" {
		t.Skip("SPACE_SUMMARY=all, archive or model list")
	}
	t.Chdir("../..")
	dir := spaceBuild
	if key == "archive" {
		dir = spaceDir + "runs/"
	}
	b := pgTables{}
	b.line("revisit", "model,policy,events,first_second,second_third,match_inputs,match_pairs,match_equal_input_mean,greedy_above_both")
	n := 0
	for _, s := range pgSeeds {
		for _, a := range onArms {
			name := pgName(a, s)
			if key == "all" || key == "archive" || slices.Contains(strings.Split(key, ","), name) {
				spaceAggregate(t, b, dir, name)
				n++
			}
		}
	}
	if key != "archive" && key != "all" && n != len(strings.Split(key, ",")) {
		t.Fatal("bad model list", key)
	}
	if key == "archive" {
		saved, e := os.ReadFile(spaceDir + "revisit.csv")
		if e != nil || string(saved) != b["revisit"].String() {
			t.Fatal("different summary", e)
		}
	} else {
		b.save(spaceBuild)
	}
	fmt.Print(b["revisit"].String())
}

func TestRepSpaceAlignment(t *testing.T) {
	// The first prediction follows a shared prompt. It must NOT become a
	// consumed character of the first cycle even when the cycle starts at 1.
	s := &spaceTrace{}
	s.Example.Repeat = onPoint{1, 3, 6, 2, 0}
	s.Text[1] = []rune(strings.Repeat("AB", 24))
	for j := range 3 {
		s.Text[j] = s.Text[1]
		for k := range s.H[j] {
			if k == 0 {
				s.H[j][k] = []float32{-1, -1}
			} else if k%2 == 0 {
				s.H[j][k] = []float32{0, 1}
			} else {
				s.H[j][k] = []float32{1, 0}
			}
		}
	}
	b := pgTables{}
	spaceRevisit(b, "Test", 0, s)
	if strings.Count(b["Test-return"].String(), ",1.0000000000,1.0000000000,0,0.0000000000") != 3 {
		t.Fatal(b)
	}
	p := spaceChoiceFor([]float32{2, 2, 1, 5}, 1)
	if p.Top != [3]int{3, 0, 1} || p.Rank != 3 || math.Abs(p.P[2]-p.Probability) > 1e-10 {
		t.Fatal(p)
	}
}

// Cross-window controls fix the last four input characters. Descriptive:
// occurrences in the same corpus or generated from it are not independent.
func TestRepSpaceSuffix(t *testing.T) {
	if os.Getenv("SPACE_SUFFIX") != "1" {
		t.Skip("SPACE_SUFFIX=1")
	}
	t.Chdir("../..")
	b := pgTables{}
	b.line("suffix", "model,word,comparison,points,pairs,mean_cosine")
	for _, arm := range onArms {
		var a spaceFile
		pgJSON(spaceBuild+pgName(arm, 42)+".json", &a)
		for _, v := range a.Clouds {
			rows := v.Projection.Raw
			if len(rows) != len(v.Samples)*96*4 {
				t.Fatal("size", v.Word)
			}
			states := make([][]float32, len(v.Samples))
			var train, first []int
			var adjacent [][2]int
			type key struct {
				src string
				row int
			}
			known := map[key]int{}
			for i, p := range v.Samples {
				states[i] = make([]float32, 96)
				for k := range states[i] {
					states[i][k] = math.Float32frombits(binary.LittleEndian.Uint32(rows[4*(96*i+k):]))
				}
				if !strings.HasSuffix(p.Prefix, v.Word) {
					t.Fatal("wrong suffix", p)
				}
				if !strings.HasSuffix(p.Source, "-greedy") {
					train = append(train, i)
					continue
				}
				k := key{p.Source, p.Row}
				if ix, ok := known[k]; !ok {
					known[k] = i
					first = append(first, i)
				} else if v.Samples[ix].Offset+4 == p.Offset {
					adjacent = append(adjacent, [2]int{ix, i})
				}
			}
			for k, idx := range [][]int{train, first} {
				var sum float64
				var n int
				for x, i := range idx {
					for _, j := range idx[:x] {
						p, q := v.Samples[i], v.Samples[j]
						if p.Source == q.Source && p.Row == q.Row {
							continue
						}
						sum += spaceCos(states[i], states[j])
						n++
					}
				}
				if n == 0 {
					t.Fatal("insufficient contexts", a.Model, v.Word)
				}
				b.line("suffix", "%s,%s,%s,%d,%d,%.9f", a.Model, v.Word, []string{"different-training", "different-greedy"}[k], len(idx), n, sum/float64(n))
			}
			var sum float64
			for _, ij := range adjacent {
				sum += spaceCos(states[ij[0]], states[ij[1]])
			}
			n := len(adjacent)
			if n == 0 {
				t.Fatal("no adjacent pairs")
			}
			b.line("suffix", "%s,%s,same-greedy,%d,%d,%.9f", a.Model, v.Word, n*2, n, sum/float64(n))
		}
	}
	b.save(spaceBuild)
	fmt.Print(b["suffix"].String())
}

// Small tables for the illustrative plots. Do not export raw hidden or
// embedding vectors, training passages, held-out text or future labels.
func TestRepSpaceIllustrations(t *testing.T) {
	if os.Getenv("SPACE_PLOT") != "1" {
		t.Skip("SPACE_PLOT=1")
	}
	t.Chdir("../..")
	var a spaceFile
	pgJSON(spaceBuild+"Target-42.json", &a)
	c := a.Cases[0]
	alpha := []rune(a.Alphabet)
	if a.Model != "Target-42" || c.ID != 77 || len(c.Projection.XYZ) != 3*spaceSteps || len(c.Choices) != 3*spaceSteps {
		t.Fatal("wrong illustration")
	}
	unpack := func(p spaceProjection, k int) []float32 {
		row := make([]float32, 96)
		for i := range row {
			row[i] = math.Float32frombits(binary.LittleEndian.Uint32(p.Raw[4*(k*len(row)+i):]))
		}
		return row
	}
	b := pgTables{}
	b.line("trajectory", "model,source,row,policy,position,pc1,pc2,pc3,cosine_lag4")
	b.line("decisions", "model,source,row,policy,position,p_comma,p_ni,logit_comma_minus_ni,cosine_lag4")
	b.line("projections", "model,group,n,pc1_fraction,pc2_fraction,pc3_fraction")
	b.line("cloud", "model,suffix,source,pc1,pc2,pc3,p_so,top_so")
	report := func(group string, p spaceProjection) {
		b.line("projections", "%s,%s,%d,%.10f,%.10f,%.10f", a.Model, group, len(p.XYZ), p.Fraction[0], p.Fraction[1], p.Fraction[2])
	}
	report("Wiki77", c.Projection)
	pos := 0
	for k, point := range c.Projection.XYZ {
		j, i := k/spaceSteps, k%spaceSteps
		var sim string
		h := unpack(c.Projection, k)
		if i >= 4 {
			sim = fmt.Sprintf("%.10f", spaceCos(h, unpack(c.Projection, k-4)))
		}
		common := fmt.Sprintf("%s,Wiki,%d,%s,%d", a.Model, c.ID, []string{"original", "greedy", "top20"}[j], i+1)
		b.line("trajectory", "%s,%.10f,%.10f,%.10f,%s", common, point[0], point[1], point[2], sim)
		if j != 1 || i < 1 || []rune(c.Text[1])[i-1] != '時' {
			continue
		}
		pos++
		// Verify the plotted probabilities using an independent float64 dot
		// product of each stored readout row with the observed hidden vector.
		q := c.Choices[k]
		var prob, gap [2]float64
		for id, r := range []rune{'、', 'に'} {
			idx := slices.Index(alpha, r)
			rank := slices.Index(q.Top[:], idx)
			if rank < 0 {
				t.Fatal("missing candidate", i, r)
			}
			prob[id] = q.P[rank]
			for l, x := range unpack(a.Embedding, idx) {
				gap[id] += float64(x) * float64(h[l])
			}
		}
		d := gap[0] - gap[1]
		if math.Abs(math.Log(prob[0]/prob[1])-d) > 1e-4 {
			t.Fatal("log odds", i)
		}
		b.line("decisions", "%s,%.10f,%.10f,%.10f,%s", common, prob[0], prob[1], d, sim)
	}
	if pos != 11 {
		t.Fatal(pos)
	}
	for i, v := range a.Clouds {
		report([]string{"sonotoki", "sonogo"}[i], v.Projection)
		for k, p := range v.Samples {
			xyz := v.Projection.XYZ[k]
			b.line("cloud", "%s,%s,%s,%.10f,%.10f,%.10f,%.10f,%d", a.Model, v.Word, p.Source, xyz[0], xyz[1], xyz[2], p.So, qBool(alpha[p.Choice.Top[0]] == 'そ'))
		}
	}
	b.save(spaceBuild)
	fmt.Print(b["decisions"].String())
}
