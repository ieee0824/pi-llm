package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

func TestSchedule(t *testing.T) {
	runs := schedule(false)
	if len(runs) != 32 {
		t.Fatal("wrong number of launches")
	}
	for i, r := range runs {
		if r.Pair != i/4+1 || r.Order != 1+i%2 || r.Task == "pilot" {
			t.Fatal(r)
		}
		if r.Mode != []string{"chat", "agent"}[i/2%2] || r.Task != map[byte]string{'J': "rises", 'E': "sign"}["JEJEEJEJ"[i/4]] {
			t.Fatal(r)
		}
		pythonFirst := ([]bool{true, false, false, true, true, false, false, true})[r.Pair-1] != (r.Mode == "agent")
		if (r.Version == "python") != (pythonFirst == (r.Order == 1)) {
			t.Fatal(r)
		}
		for k, prompt := range prompts[r.Task] {
			if prompt == "" || strings.Contains(prompt, []string{"def", "func"}[k]) {
				t.Fatal("ambiguous PTY marker")
			}
		}
	}
}

func TestStats(t *testing.T) {
	s := stats{First: 1, LastText: 3, Last: 4, Outputs: 8}
	if s.speed() != 2 || s.speedText() != 3 {
		t.Fatal("do not count first prediction or EOG as continuation tokens")
	}
	var c comparison
	c.add(10, 8, false)
	c.add(2, 3, false)
	if c.a.median() != 6 || c.b.median() != 5.5 || c.diff.median() != -0.5 || math.Abs(c.pct.median()-15) > 1e-12 || c.wins != 1 || c.losses != 1 {
		t.Fatal(c)
	}
	c.add(10, 12, true)
	if c.wins != 2 || c.a.median() != 10 || c.diff.median() != 1 {
		t.Fatal(c)
	}
}

func fixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPilot(t *testing.T) {
	log := fixture(t, "pilot.jsonl")
	pairs, err := pairsFrom(bytes.NewReader(log))
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 || pairs[0].py.Trial.Order != 1 || pairs[1].py.Trial.Order != 2 {
		t.Fatal("order normalization")
	}
	var summary bytes.Buffer
	if err = report(bytes.NewReader(log), &summary); err != nil || !strings.Contains(summary.String(), "4 matched requests per host") {
		t.Fatal(err)
	}
	if _, err = pairsFrom(bytes.NewReader(fixture(t, "pilot-partial.jsonl"))); err == nil {
		t.Fatal("accepted partial run")
	}
	// Mutation of any matching condition must invalidate the pair, even
	// when lengths and every other observation still agree.
	for _, edit := range []func(*result){
		func(r *result) { r.Trial.Order = 1 },
		func(r *result) { r.Turns[0].InputSHA = strings.Repeat("b", 64) },
		func(r *result) { r.Turns[0].Top2SHA = strings.Repeat("c", 64) },
		func(r *result) { r.Turns[1].Skipped = 0 },
		func(r *result) { r.Turns[0].Display = 0.1 },
		func(r *result) { r.Turns[1].EOG = false },
		func(r *result) { r.Turns[0].Accepted = nil },
	} {
		lines := bytes.Split(log, []byte("\n"))
		var row result
		if err := json.Unmarshal(lines[1], &row); err != nil {
			t.Fatal(err)
		}
		edit(&row)
		lines[1], err = json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pairsFrom(bytes.NewReader(bytes.Join(lines, []byte("\n")))); err == nil {
			t.Fatal("accepted invalid trial")
		}
	}
}

func TestOldScreenRedraw(t *testing.T) {
	s := stats{ToHTTP: 0.034, FirstHTTP: 7.226}
	if s.firstDisplay([]float64{0.021, 6.9, 7.24, 7.361, 7.42}) != 7.361 || s.firstDisplay([]float64{0.021}) != 0 {
		t.Fatal("counted a redraw before new content")
	}
}

func TestRecordedRun(t *testing.T) {
	board := fixture(t, "board.jsonl")
	markers := fixture(t, "markers.jsonl")
	if _, err := pairsFrom(bytes.NewReader(fixture(t, "interrupted.jsonl"))); err == nil {
		t.Fatal("accepted interrupted run")
	}
	var out bytes.Buffer
	if err := report(bytes.NewReader(board), &out); err != nil || !strings.Contains(out.String(), "32 matched requests per host") {
		t.Fatal("main report", err)
	}
	out.Reset()
	if err := auditResults(bytes.NewReader(board), bytes.NewReader(markers), &out); err != nil || strings.Count(out.String(), "matches 4 pairs") != 8 {
		t.Fatal("diagnostic replay", err)
	}
	if err := auditResults(bytes.NewReader(board), bytes.NewReader(fixture(t, "pilot.jsonl")), &out); err == nil {
		t.Fatal("pilot is not an audit")
	}
}

func TestSetupTimings(t *testing.T) {
	board := fixture(t, "board.jsonl")
	for name, n := range map[string]int{"startup.jsonl": 16, "direct.jsonl": 8} {
		var log bytes.Buffer
		if err := setupResults(bytes.NewReader(board), bytes.NewReader(fixture(t, name)), &log); err != nil {
			t.Fatal(err)
		}
		if strings.Count(log.String(), "\n") != n+1 {
			t.Fatal("wrong number of comparisons")
		}
	}
	if err := setupResults(bytes.NewReader(board), bytes.NewReader(fixture(t, "markers.jsonl")), &bytes.Buffer{}); err == nil {
		t.Fatal("expected distinct schedules for separate diagnostics")
	}
}
