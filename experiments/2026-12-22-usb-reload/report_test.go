package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRecordedTimes(t *testing.T) {
	t.Chdir("../..")
	var out strings.Builder
	if err := report(&out, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"icount,control,3,1731955.0,1731952,1731957",
		"diagnostic.csv,16,cpu,fast_post,4,1597068.5,1596329,1597574",
		"diagnostic.csv,16,auto,post60s,7,1069001.0,1068327,1069216",
		"late64.csv,64,cpu,pooled,6,9044371.0,9044317,9044446",
		"demand16.csv,16,auto,post60s,7,",
		"demand64.csv,64,cpu,pooled,6,",
	} {
		if !strings.Contains(out.String(), want) {
			t.Error("missing timing summary", want)
		}
	}
}

func TestProbeFormat(t *testing.T) {
	const input = "pi-llm / qpu\nmask=3\nhead\ngate\nclocks hi=1 lo=11 cycles=1400000 probe_us=2000 arm=700000000 core=250000000 v3d=250000000 sdram=na temp_mc=33000 throttled=0 timeout=0\n[done]"
	for _, boost := range []bool{false, true} {
		var buf bytes.Buffer
		d := device{start: time.Now(), clocks: &buf}
		msg := input
		if boost {
			msg = strings.Replace(msg, "timeout=0", "timeout=0 boost_error=0 up_us=4100 down_us=4300 run_arm=1000000000", 1)
		}
		if err := d.recordClock("initial", msg); err != nil {
			t.Fatal(err)
		}
		records, e := csv.NewReader(&buf).ReadAll()
		if e != nil || len(records) != 2 {
			t.Fatal(records, e)
		}
		r := records[1]
		if r[2] != "4294.967307" || r[5] != "700.000" || r[9] != "na" || (boost && (len(r) != 22 || r[16] != "1000000000")) || (!boost && len(r) != 13) {
			t.Error(r)
		}
		for _, bad := range []string{"", strings.Replace(msg, "probe_us=2000", "probe_us=0", 1), strings.Replace(input, "timeout=0", "timeout=0 boost_error=4", 1)} {
			if d.recordClock("invalid", bad) == nil {
				t.Error("accepted invalid sample", bad)
			}
		}
	}
}

func TestClockTimesAndCounts(t *testing.T) {
	for _, tc := range []struct {
		name            string
		probes, samples int
	}{
		{"clocks", 92, 28}, {"late64-clocks", 14, 12},
		{"burst16-clocks", 92, 28}, {"burst64-clocks", 14, 12},
		{"demand16-clocks", 92, 28}, {"demand64-clocks", 14, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := os.Open(tc.name + ".csv")
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			rows, err := csv.NewReader(file).ReadAll()
			if err != nil || len(rows) != tc.probes+1 {
				t.Fatal(len(rows), err)
			}
			samples := 0
			var host, pi float64
			for _, row := range rows[1:] {
				var h, p float64
				if _, e := fmt.Sscan(row[1]+" "+row[2], &h, &p); e != nil || h <= host || p <= pi {
					t.Fatal("invalid time", row)
				}
				host, pi = h, p
				if strings.HasSuffix(row[0], "-qpu") {
					if !strings.HasPrefix(row[0], fmt.Sprintf("%02d-", samples)) {
						t.Fatal(row)
					}
					samples++
				}
				if row[12] != "0" || len(row) > 13 && row[13] != "0" {
					t.Fatal("failed probe", row)
				}
			}
			if samples != tc.samples {
				t.Error("incomplete generation probes", samples)
			}
		})
	}
}
