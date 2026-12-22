package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Reproduce the published timings from the original device transcript.
// No GPU, SD card, model file or USB connection is needed.
func TestRecordedRun(t *testing.T) {
	t.Chdir("../..")
	var timing, checks bytes.Buffer
	summarize(dir+"pi.log", &timing, &checks)
	for name, got := range map[string][]byte{
		"summary.csv":    timing.Bytes(),
		"validation.log": checks.Bytes(),
	} {
		want, err := os.ReadFile(dir + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("replaying pi.log did not reproduce %s", name)
		}
	}
}

// Synthetic timestamps and profiles for parser tests only. They never
// enter experiment logs. Test both transports and reject invalid evidence.
func synthetic(refs []reference, sd bool) string {
	var b strings.Builder
	line := func(s string, args ...any) { fmt.Fprintf(&b, s+"\n", args...) }
	slot := func(i int) {
		if sd {
			line("SLOT %d usb_stage=2 start_us=0", i)
		}
	}
	slot(0)
	for i := 16; i < 339; i += 16 {
		line("AUDIT %d 339", i)
	}
	line("AUDIT 339 339")
	line("[done]")
	slot(1)
	for i := range 23 {
		line("CHECK frame=%d n=%d m=384 k=1280 g=128 gpu_us=1", i, 3-2*(i%2))
	}
	for _, k := range []int{26, 28, 26, 28} {
		line("CHECK frame=%d n=%d m=384 k=1280 g=128 gpu_us=1", k, 3-(k-26))
	}
	line("CHECK frame=338 n=3 m=4096 k=1280 g=768 gpu_us=1")
	line("PASS cases=28 values=33408 max_norm_e9=5 v3d=250000000")
	line("[done]")
	for q, order := range []string{"ABCDEF", "EDCBAF", "CDEABF"} {
		ref := refs[q]
		for i, m := range order {
			slot(q*6 + i + 2)
			line("TRIAL %d %c %q", q+1, m, ref.prompt)
			line("INPUT %s", ref.input)
			for j, top := range ref.top {
				for level := 6; level <= 24; level += 6 {
					line("LAYER %d %d", len(strings.Fields(ref.input))+j, level)
				}
				cpu, prep, wait, collect, lo, hi, overlap, calls, ahead := 300, 0, 0, 0, 0, 0, 0, 0, 0
				if strings.ContainsRune("BCE", m) {
					cpu, prep, wait, collect, lo, hi, calls = 0, 10, 100, 10, 90, 100, 265
				}
				if m == 'C' || m == 'E' {
					overlap, ahead, wait = 70, 264, 30
				}
				line("PROFILE %c %d frames=265 unpack=500 embed=10 cpu=%d prep=%d wait=%d collect=%d gpu_lo=%d gpu_hi=%d overlap_lo=%d overlap_hi=%d calls=%d ahead=%d v3d=250000000", m, j+1, cpu, prep, wait, collect, lo, hi, overlap, overlap, calls, ahead)
				line("TOKEN %d %s %d", j+1, top, (j+1)*1000)
			}
			line("TEXT %s", ref.text)
			line("STATS tokens=6 eos=0 first_us=1000 decode_us=5000 total_us=6000 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 temp_mc=40000 flags=0 sd_mode=1 load_us=1000")
			line("[done]")
			if !sd {
				line("RESULT tokens=6 first_us=1000 decode_us=5000 total_us=6000 wall_first_us=1010 wall_us=6010 tok_s=1000.00000 text=%q", ref.text)
			}
		}
	}
	line("COMPLETE trials=18")
	return b.String()
}
func TestTransportAndFailures(t *testing.T) {
	t.Chdir("../..")
	refs := []reference{referenceAt(zero + "development.log"), referenceAt(zero + "confirm.log"), referenceAt(dir + "reference.log")}
	path := filepath.Join(t.TempDir(), "fixture.log")
	for _, sd := range []bool{false, true} {
		raw := synthetic(refs, sd)
		if e := os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		rows := parse(path, refs, io.Discard)
		if len(rows) != 18 || rows[0].stats["decode_us"] != 5000 || (rows[0].wall == 0) != sd {
			t.Fatal("timing")
		}
		// Even in C, with 70 us of GPU/decode overlap, the GPU elapsed
		// and embedding time must not be counted twice.
		for i, want := range []int64{200, 380, 450} {
			if got := rows[i].phases[2]["other"]; got != want {
				t.Fatalf("mode %s, residual %d want %d", rows[i].mode, got, want)
			}
		}
		for _, pair := range [][2]string{
			{"calls=265", "calls=264"}, {"overlap_lo=70", "overlap_lo=0"},
			{"cpu=300", "cpu=501"}, {"gpu_hi=100", "gpu_hi=1001"},
			{"overlap_lo=70", "overlap_lo=50"},
			{"flags=0", "flags=1"}, {"first_us=1000", "first_us=2000"},
			{"TRIAL 2 E", "TRIAL 2 D"}, {"max_norm_e9=5", "max_norm_e9=1200000"},
			{"TOKEN 1 1791 ", "TOKEN 1 1792 "}, {"COMPLETE trials=18", ""},
		} {
			func() {
				bad := strings.Replace(raw, pair[0], pair[1], 1)
				if bad == raw {
					t.Fatal("fixture missing", pair[0])
				}
				if e := os.WriteFile(path, []byte(bad), 0600); e != nil {
					t.Fatal(e)
				}
				defer func() {
					if recover() == nil {
						t.Fatal("invalid transcript accepted", pair)
					}
				}()
				parse(path, refs, io.Discard)
			}()
		}
	}
}
