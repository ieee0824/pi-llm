package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const projectionDir = "../2026-12-24-sarashina-q4-cpu/"
const gateDir = "../2026-12-24-sarashina-silu/"
const inputDir = "../2026-12-24-sarashina-qpu-input/"

func mustReject(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("accepted invalid evidence")
		}
	}()
	fn()
}

func TestSavedRuns(t *testing.T) {
	for _, dir := range []string{"", projectionDir, gateDir, inputDir} {
		paths, err := filepath.Glob(dir + "*.log")
		if err != nil || len(paths) == 0 {
			t.Fatalf("no archived logs in %q: %v", dir, err)
		}
		for _, p := range paths {
			t.Run(filepath.Base(p), func(t *testing.T) {
				if strings.HasSuffix(p, "-failed.log") {
					mustReject(t, func() { measure([]string{p}) })
				} else {
					measure([]string{p})
				}
			})
		}
	}
}

func TestConfirmationCountsAndMedians(t *testing.T) {
	for _, tc := range []struct {
		base      string
		one, many int
	}{
		{"pi-cv-confirm", 49630, 329437},
		{"cf-confirm", 44633, 659635},
	} {
		s := measure([]string{tc.base + ".log", tc.base + "2.log"})
		for n, want := range map[int]int{1: tc.one, 16: tc.many} {
			data := s.rows[key{2047, n, 1}].us
			if len(data) != 12 || median(data) < float64(want)-0.5 || median(data) > float64(want)+0.5 {
				t.Fatalf("%s n=%d: %v", tc.base, n, data)
			}
		}
	}
	s := measure([]string{projectionDir + "pi-pcv-check.log"})
	for n, frames := range map[int]int{1: 254, 16: 11} {
		for c := 0; c < 2; c++ {
			v := s.rows[key{0, n, c}]
			if len(v.us) != 6 || v.frames != frames {
				t.Fatalf("bad held-out shape %+v", v)
			}
		}
	}
	for _, pair := range [][]string{
		{"cf-confirm.log", "cs-confirm.log"},
		{"cf-confirm.log", "cf-icount.log"},
		{"cf-confirm.log", "cf-128-confirm.log"},
		{"cf-confirm.log", "cf-smoke.log"},
		{"pi-fv-smoke.log", "fv-smoke.log"},
	} {
		mustReject(t, func() { measure(pair) })
	}
}

func TestLiveScoresAgainstPairedReference(t *testing.T) {
	measure([]string{"pi-fv-full.log", "pi-full-live.log"})
	measure([]string{"pi-fv-short.log", "pi-short-live.log"})
	measure([]string{"sim-prior-short.log", "sim-short-live.log"})
	// An internally valid standalone record must still fail the comparison
	// if only one bit of the second-best score was changed.
	b, err := os.ReadFile("pi-short-live.log")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "score.log")
	edited := strings.Replace(string(b), "13277 413cce82 ", "13277 413cce83 ", 1)
	if edited == string(b) {
		t.Fatal("test fixture changed")
	}
	if err := os.WriteFile(p, []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	measure([]string{p})
	mustReject(t, func() { measure([]string{"pi-fv-short.log", p}) })
}

func TestHostClock(t *testing.T) {
	reportHost("fs-full.log", "fs-host.txt")
	const data = "seconds cpu tag\n10.001 59:59.80 pair1A\n11.1 1:00:00.90 pair1A\n12.2 60:02.01 pair1B\n"
	trials := []trial{{tag: "pair1A"}, {tag: "pair1B"}}
	s := hostSamples([]byte(data), trials)
	if len(s["pair1A"]) != 2 || len(s["pair1B"]) != 1 || s["pair1A"][1].cpu != 3600.9 {
		t.Fatal(s)
	}
	for _, v := range []string{
		"13.2 60:03.01 pair1A", "13.2 60:04.01 pair2B", "11.5 60:03.01 pair1B",
		"13.2 60:01.1 pair1B", "13.2 61:60.00 pair1B", "NaN 60:05.0 pair1B",
	} {
		mustReject(t, func() { hostSamples([]byte(data+v), trials) })
	}
}

func TestRejectCorruption(t *testing.T) {
	for _, tc := range []struct{ path, old, new string }{
		{inputDir + "pi-input-check.log", "input_hits=72", "input_hits=144"},
		{inputDir + "pi-input-check.log", "input_hits=144", "input_hits=143"},
		{inputDir + "pi-input-check.log", `\xe8`, `\xe9`},
		{gateDir + "pi-gate-check.log", "gate_jobs=24", "gate_jobs=23"},
		{gateDir + "pi-gate-check.log", "gate_hi=165087", "gate_hi=165088"},
		{"pi-short-live.log", "gate_jobs=24", "gate_jobs=0"},
		{"pi-short-live.log", "v3d=300000000", "v3d=250000000"},
		{"pi-cv-confirm.log", "crc=2901967369", "crc=2901967368"},
		{"pi-cv-confirm.log", "case=0 timed=0", "case=1 timed=0"},
		{"pi-cv-confirm.log", "us=1109 put=", "us=0 put="},
		{"pi-cv-confirm.log", "gpu_checked=true", "gpu_checked=false"},
		{"pi-cv-confirm.log", "image_crc=792ae122", "image_crc=792ae120"},
		{"pi-cv-confirm.log", "model_crc=96b9bf49", "model_crc=96b9bf48"},
		{"pi-cv-confirm.log", "packed_crc=e6d9b407", "packed_crc=00000000"},
		{"pi-cv-confirm.log", "[done]", ""},
		{projectionDir + "pc-check2.log", "m=1280 k=1280", "m=1280 k=1600"},
		{projectionDir + "pc-check2.log", "index=26", "index=27"},
		{"pi-fv-smoke.log", "KVROUTE B", "KVROUTE A"},
		{"pi-fv-smoke.log", "PREFIX 0", "PREFIX 1"},
		{"pi-fv-smoke.log", "INPUT 9 5875", "INPUT 9 5874"},
		{"pi-fv-smoke.log", "PROFILE Y 2", "PROFILE F 2"},
		{"pi-fv-smoke.log", "run_arm=1000000000", "run_arm=700000000"},
		{"pi-fv-smoke.log", "end_arm=1000000000", "end_arm=700000000"},
		{"pi-fv-smoke.log", "flags=0", "flags=1"},
		{"pi-fv-smoke.log", "4194662f", "4194662e"},
		{"pi-fv-smoke.log", "15755 4159e27e", "15754 4159e27e"},
		{"pi-fv-smoke.log", "4159e27e", "4159e27f"},
		{"pi-fv-smoke.log", "PIECE 1 5875 e7abb9", "PIECE 1 5875 e7abb8"},
		{"pi-fv-smoke.log", "TEXT 竹細工", "TEXT 竹"},
		{"pi-fv-smoke.log", "SUMMARY input=14", "SUMMARY input=15"},
		{"pi-fv-smoke.log", "RESULT tokens=2", "RESULT tokens=1"},
		{"pi-fv-smoke.log", "\nPASS\n", "\n"},
	} {
		t.Run(tc.old, func(t *testing.T) {
			b, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), tc.old) {
				t.Fatal("test fixture changed")
			}
			file := filepath.Join(t.TempDir(), "test.log")
			if err = os.WriteFile(file, []byte(strings.Replace(string(b), tc.old, tc.new, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			mustReject(t, func() { measure([]string{file}) })
		})
	}
}
