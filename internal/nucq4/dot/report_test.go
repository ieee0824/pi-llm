package dot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const testRoot = "../../.."

func archive(t *testing.T) measurements {
	t.Helper()
	var data measurements
	if err := load(filepath.Join(testRoot, experiment, "board.json"), &data); err != nil {
		t.Fatal(err)
	}
	return data
}
func TestSavedMeasurements(t *testing.T) {
	data := archive(t)
	r, err := buildReport(data)
	if err != nil {
		t.Fatal(err)
	}
	if r.Totals != (totals{82, 6912, 1472, 912734290}) || r.Winner != 4 || r.DevWins != 0 || r.DevPass || r.Supported {
		t.Fatal(r.Totals, r.Winner, r.DevWins)
	}
	if r.Short["target_ms"].Pairs != 8 || r.PackedShort["target_ms"].Pairs != 8 {
		t.Fatal("paired coverage")
	}
	var out bytes.Buffer
	if err = Run(context.Background(), testRoot, []string{"report"}, &out); err != nil {
		t.Fatal(err)
	}
	// Digest of the full Go report after comparison to the legacy JSON by value.
	if got := q4.Digest(out.Bytes()); got != "6721d852488d6b9cb69d2b2b36fa3e268517d9717d45cb9c3d9d38fa9777deb4" {
		t.Fatalf("summary changed: %s", got)
	}
	path := filepath.Join(t.TempDir(), "board.json")
	if err = export(path, data); err != nil {
		t.Fatal(err)
	}
	if err = export(path, data); !os.IsExist(err) {
		t.Fatal("replaced existing report", err)
	}
	orig, err := os.ReadFile(filepath.Join(testRoot, experiment, "board.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(orig, got) {
		t.Fatal("archive changed", err)
	}
}
func TestSchedule(t *testing.T) {
	rows := archive(t).Samples[dev]
	for _, m := range []int{1, 2, 3, 4} {
		for i := range rows {
			if rows[i].Variant == m {
				rows[i].Hz *= 3
			}
		}
		w, n, pass, e := choose(rows)
		if e != nil || w != m || n != 5 || !pass {
			t.Fatal(w, n, pass, e)
		}
		for i := range rows {
			if rows[i].Variant == m {
				rows[i].Hz /= 3
			}
		}
	}
	rows[1].Hz *= 100
	if w, _, _, e := choose(rows); e != nil || w != 4 {
		t.Fatal("audit samples affected selection", w, e)
	}
	for i := range modes {
		for j := range modes {
			if rows[5+i*5+j].Variant != (i+j)%modes {
				t.Fatal("unbalanced development")
			}
		}
	}
	for _, name := range names[1:] {
		rows := archive(t).Samples[name]
		if err := check(rows[:len(rows)-1], name, 4); err == nil {
			t.Fatal("missing trial")
		}
		if err := check(append(slices.Clone(rows), rows[0]), name, 4); err == nil {
			t.Fatal("extra trial")
		}
		rows[0], rows[1] = rows[1], rows[0]
		if err := check(rows, name, 4); err == nil {
			t.Fatal("reordered trials")
		}
	}
}
func TestRejectAlteredMeasurements(t *testing.T) {
	for name, change := range map[string]func(*row){
		"top2":         func(r *row) { r.Top2 = strings.Repeat("a", 64) },
		"first":        func(r *row) { r.First = strings.Repeat("a", 64) },
		"routes":       func(r *row) { r.Stats.Routes = strings.Repeat("a", 64) },
		"logits":       func(r *row) { r.Stats.Logits = strings.Repeat("a", 64) },
		"eog":          func(r *row) { r.EOG = !r.EOG },
		"input":        func(r *row) { r.InputHash = strings.Repeat("a", 64) },
		"skip":         func(r *row) { r.Skipped = 16 },
		"dot":          func(r *row) { r.Dot[0]++ },
		"guard":        func(r *row) { r.Stats.Restored[1]++ },
		"cpu":          func(r *row) { r.Stats.Entered = r.Stats.Entered[:3]; r.Stats.Restored = r.Stats.Entered },
		"timing":       func(r *row) { r.Opt[1]++ },
		"phase":        func(r *row) { r.Phase = nil },
		"partition":    func(r *row) { r.Decode[3]++; r.Decode[4] = r.Stats.Ticks[4] + 1 },
		"schedule":     func(r *row) { r.Batch[1]++ },
		"expert":       func(r *row) { r.Experts[1]++ },
		"invalid emit": func(r *row) { r.Emit = nil },
		"audit":        func(r *row) { r.Audit = false },
		"variant":      func(r *row) { r.Variant = 7 },
		"inputs":       func(r *row) { r.Inputs = 0 },
		"clock":        func(r *row) { r.TPS = 123 },
	} {
		t.Run(name, func(t *testing.T) {
			rows := archive(t).Samples[dev]
			change(&rows[1])
			if _, _, _, e := choose(rows); e == nil {
				t.Fatal("accepted invalid row")
			}
		})
	}
	d := archive(t)
	d.Micro[1].Dot[0]--
	if _, e := buildReport(d); e == nil {
		t.Fatal("bad micro path")
	}
	d = archive(t)
	for i := range 2 {
		d.Packed["go"][i].Stats.Logits = strings.Repeat("a", 64)
	}
	if e := check(d.Packed["go"], "go", 1); e != nil {
		t.Fatal(e)
	}
	if _, e := buildReport(d); e == nil {
		t.Fatal("independent controls disagree")
	}
	d = archive(t)
	delete(d.Packed, "go")
	if _, e := buildReport(d); e == nil {
		t.Fatal("accepted incomplete packed series")
	}
}
func TestPackedInstructionCounts(t *testing.T) {
	r := row{Predictions: 2, Variant: 1, Dot: []int{0, blocks / 2, blocks / 2}}
	values, err := estimate(r)
	if err != nil || values["control"] != blocks/2 || values["word"] != blocks/2 || values["byte"] != blocks/4 || values["packed"] != 3*blocks/4 {
		t.Fatal(values, err)
	}
	r.Dot[0]++
	r.Dot[1]--
	if _, err = estimate(r); err == nil {
		t.Fatal("partial tile")
	}
}
func TestWrongLocalScores(t *testing.T) {
	tmp := t.TempDir()
	if e := save(filepath.Join(tmp, "samples.json"), archive(t).Samples["go"]); e != nil {
		t.Fatal(e)
	}
	if e := q4.WriteNew(filepath.Join(tmp, "first.f32"), make([]byte, q4.VocabSize*4)); e != nil {
		t.Fatal(e)
	}
	if _, _, e := readCase(tmp); e == nil || !strings.Contains(e.Error(), "stored first prediction") {
		t.Fatal(e)
	}
}
func vector(v []int) string { raw, _ := json.Marshal(v); return string(raw) }
func info(s stats) string {
	line := fmt.Sprintf("ids=%s jobs=%d work=%s entered=%s restored=%s ticks=%s total=%d", vector(s.IDs), s.Jobs, vector(s.Work), vector(s.Entered), vector(s.Restored), vector(s.Ticks), s.Total)
	if s.Logits != "" {
		line += " logits=" + s.Logits + " routes=" + s.Routes
	}
	return line
}
func TestParseStatsAndMicro(t *testing.T) {
	data := archive(t)
	for _, r := range data.Micro {
		line := fmt.Sprintf("Q4 TEST x-tvfast 4 dot %d %s shape=%s prep=%d dot=%s", 4*microRows, info(r.Stats), vector(r.Shape), r.Prep, vector(r.Dot))
		m, e := parseMicro(line, step{r.Trial, r.Mode}, r.Hz)
		if e != nil || !reflect.DeepEqual(r, m) {
			t.Fatal(e, m)
		}
		if _, e = parseMicro(line+" 0", step{}, r.Hz); e == nil {
			t.Fatal("bad micro line")
		}
	}
	for _, r := range data.Samples[dev] {
		s, e := parseStats(info(r.Stats), r.Audit)
		if e != nil || !reflect.DeepEqual(s, r.Stats) {
			t.Fatal(s, e)
		}
		if _, e = parseStats(info(r.Stats), !r.Audit); e == nil {
			t.Fatal("bad audit info")
		}
	}
	text := `[[6,4,"3f800000","00000000"],[7,9,"bf800000","bf800000"]]`
	if tokenDigest([]q4.Prediction{{ID: 6, Second: 4, Score: 0x3f800000}, {ID: 7, Second: 9, Score: 0xbf800000, RunnerUp: 0xbf800000}}) != q4.Digest([]byte(text)) {
		t.Fatal("top two encoding")
	}
}
