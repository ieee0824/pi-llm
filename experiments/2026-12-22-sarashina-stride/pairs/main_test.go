package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestPairedOutput(t *testing.T) {
	b, e := os.ReadFile("../eg.log")
	if e != nil {
		t.Fatal(e)
	}
	want, e := os.ReadFile("../eg-summary.txt")
	if e != nil {
		t.Fatal(e)
	}
	expected, e := os.ReadFile("../eg.csv")
	if e != nil {
		t.Fatal(e)
	}
	src := string(b)
	parts := strings.Split(src, "TRIAL ")[1:]
	if len(parts) != 6 {
		t.Fatal(len(parts))
	}
	var x strings.Builder
	for _, k := range []int{0, 3, 4, 5, 2, 1} {
		x.WriteString("TRIAL ")
		x.WriteString(parts[k])
	}
	for i, log := range []string{src, x.String()} {
		var out, report bytes.Buffer
		summarize(strings.NewReader(log), &out, &report, "EG", 3)
		if !bytes.Equal(report.Bytes(), want) || !bytes.Equal(out.Bytes(), expected) {
			t.Fatalf("case %d: %s", i, report.String())
		}
	}
}
func TestRejectMismatch(t *testing.T) {
	b, e := os.ReadFile("../eg.log")
	if e != nil {
		t.Fatal(e)
	}
	src := string(b)
	for _, s := range []string{src + src, strings.Replace(src, "TEXT ", "TEXT 異", 1), strings.Replace(src, "TOKEN 1 ", "TOKEN 1 123", 1), strings.Replace(src, "INPUT ", "INPUT 42 ", 1), strings.Replace(src, "boost_error=0", "boost_error=1", 1), src[:len(src)/2]} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("incorrectly accepted mismatched trials")
				}
			}()
			summarize(strings.NewReader(s), &bytes.Buffer{}, &bytes.Buffer{}, "EG", 3)
		}()
	}
}

func TestClockTolerance(t *testing.T) {
	for _, target := range []int{1_000_000_000, 700_000_000} {
		for _, sign := range []int{-1, 1} {
			last := target + sign*(target/100_000)
			if !nearClock(target, target, 0) || nearClock(target+sign, target, 0) || !nearClock(last, target, 10) || nearClock(last+sign, target, 10) || nearClock(600000000, target, 10) {
				t.Fatal(target, sign)
			}
		}
	}
}

func TestBuildLabels(t *testing.T) {
	b, e := os.ReadFile("../eg.log")
	if e != nil {
		t.Fatal(e)
	}
	var set strings.Builder
	for _, part := range strings.Split(string(b), "TRIAL ")[1:] {
		if strings.Fields(part)[1] == "E" {
			set.WriteString("TRIAL ")
			set.WriteString(part)
		}
	}
	if set.Len() == 0 {
		t.Fatal("no sample")
	}
	in := func() [2]io.Reader {
		return [2]io.Reader{strings.NewReader(set.String()), strings.NewReader(set.String())}
	}
	var out, report bytes.Buffer
	compareBuilds(in(), &out, &report, "E", "AB", 3, 0, false)
	if !strings.Contains(report.String(), "build=A first_collect_us=") || !strings.HasPrefix(out.String(), "prompt,build,") {
		t.Fatal(report.String())
	}
	defer func() {
		if recover() == nil {
			t.Fatal("ignored mismatched wire mode")
		}
	}()
	compareBuilds(in(), io.Discard, io.Discard, "G", "AB", 3, 0, false)
}

func TestEarlyEOS(t *testing.T) {
	b, err := os.ReadFile("../eg.log")
	if err != nil {
		t.Fatal(err)
	}
	var x strings.Builder
	for _, part := range strings.Split(string(b), "TRIAL ")[1:] {
		if strings.Fields(part)[1] == "E" {
			x.WriteString("TRIAL ")
			x.WriteString(part)
		}
	}
	src := x.String()
	first := strings.Split(src, "TOKEN 3 ")[1]
	end := strings.Replace(src, "TOKEN 3 "+strings.Fields(first)[0]+" ", "TOKEN 3 2 ", 1)
	end = strings.Replace(end, "eos=0", "eos=1", 1)
	one := strings.Split(end, "TRIAL ")[1]
	log := "TRIAL " + one
	in := func(s string) [2]io.Reader {
		return [2]io.Reader{strings.NewReader(s), strings.NewReader(s)}
	}
	var out, report bytes.Buffer
	compareBuilds(in(log), &out, &report, "E", "AB", 4, 0, true)
	if !strings.Contains(report.String(), "matched_tokens=3 matched_top2_id_score=6") || !strings.Contains(out.String(), ",3,34389406,") {
		t.Fatal(report.String(), out.String())
	}
	for _, tc := range []struct {
		log   string
		allow bool
	}{
		{log, false}, {src, true},
		{strings.Replace(log, "TOKEN 3 2 ", "TOKEN 3 1 ", 1), true},
		{strings.Replace(log, "eos=1", "eos=0", 1), true},
		{strings.Replace(log, "TOKEN 1 2379 ", "TOKEN 1 2 ", 1), true},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("accepted invalid or incomplete output")
				}
			}()
			compareBuilds(in(tc.log), io.Discard, io.Discard, "E", "AB", 4, 0, tc.allow)
		}()
	}
}
