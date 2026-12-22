package main

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestSaraMeasuredProfile(t *testing.T) {
	const base = "PROFILE C 1 frames=265 unpack=2000000 embed=30000 cpu=0 prep=20000 wait=6000 collect=5000 gpu_lo=900000 gpu_hi=905000 overlap_lo=894000 overlap_hi=899000 calls=265 ahead=264 v3d=250000000"
	for i, row := range []string{base,
		strings.Replace(base, "calls=265", "calls=264", 1),
		strings.Replace(base, "ahead=264", "ahead=0", 1),
		strings.Replace(base, "gpu_lo=900000", "gpu_lo=999999", 1),
		strings.Replace(base, "overlap_hi=899000", "overlap_hi=0", 1),
		strings.Replace(base, "PROFILE C", "PROFILE A", 1),
		base + " calls=265",
	} {
		_, e := parseSaraProfile(strings.Fields(row), "C", 1, 7)
		if (e == nil) != (i == 0) {
			t.Fatal(i, e)
		}
	}
	var tx, out bytes.Buffer
	body := saraReady + "\r\npi-llm / sarashina2.2 290MB\r\nINPUT 9 500 2 8\r\nLAYER 4 6\r\nLAYER 4 12\r\nLAYER 4 18\r\nLAYER 4 24\r\n" + base + "\r\nTOKEN 1 666 3f800000 3 3e800000 2111111\r\nTEXT 猫\r\nSTATS tokens=1 eos=0 first_us=2111111 decode_us=0 total_us=2111111 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=1 load_us=123\r\n[done]\r\n"
	d := device{&tx, bufio.NewReader(strings.NewReader(body))}
	r, e := d.saraMeasured("C", "猫", 1, 1, &out)
	if e != nil || r.text != "猫" || len(r.profiles) != 1 || tx.String() != "!:C1 猫\n" {
		t.Fatal(e, r, tx.String())
	}
	for _, mode := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N"} {
		valid := base
		switch mode {
		case "B":
			valid = strings.NewReplacer("ahead=264", "ahead=0", "overlap_lo=894000", "overlap_lo=0", "overlap_hi=899000", "overlap_hi=0").Replace(valid)
		case "A", "D", "F":
			valid = "PROFILE C 1 frames=265 unpack=10 embed=2 cpu=50 prep=0 wait=0 collect=0 gpu_lo=0 gpu_hi=0 overlap_lo=0 overlap_hi=0 calls=0 ahead=0 v3d=250000000"
		}
		if _, e := parseSaraProfile(strings.Fields(strings.Replace(valid, "PROFILE C", "PROFILE "+mode, 1)), mode, 1, 7); e != nil {
			t.Fatal(mode, e)
		}
	}
}

func TestSaraDeviceCheck(t *testing.T) {
	var good strings.Builder
	for i := 16; i < 339; i += 16 {
		fmt.Fprintf(&good, "AUDIT %d 339\n", i)
	}
	good.WriteString("AUDIT 339 339\n")
	const check = "CHECK frame=30 n=3 m=384 k=1280 g=32 gpu_us=20000\n"
	const pass = "PASS cases=1 values=1152 max_norm_e9=21 v3d=250000000\n"
	for _, tc := range []struct {
		body      string
		audit, ok bool
	}{
		{good.String(), true, true}, {"AUDIT 339 339\n", true, false},
		{check + pass, false, true}, {check, false, false}, {pass, false, false},
		{"FAULT code=1 status=00000000 v3d_error=00000000\nERROR qpu-init\n", false, false},
		{check + strings.Replace(pass, "max_norm_e9=21", "max_norm_e9=1000001", 1), false, false},
	} {
		var tx, out bytes.Buffer
		d := device{&tx, bufio.NewReader(strings.NewReader("pi-llm / sarashina2.2 290MB\n" + tc.body + "[done]\n"))}
		e := d.saraDiagnostic(tc.audit, &out)
		if (e == nil) != tc.ok || (tc.audit && tx.String() != ":R\n") || (!tc.audit && tx.String() != ":T\n") {
			t.Fatal(e, tc, tx.String())
		}
	}
}

func TestGateOverlapAccounting(t *testing.T) {
	const base = "PROFILE Y 1 frames=265 unpack=1000 embed=30 cpu=0 prep=50 wait=466 collect=50 gpu_lo=1000 gpu_hi=1500 overlap_lo=10 overlap_hi=90 calls=265 ahead=264 v3d=300000000 gate=200"
	const active = " gate_async=190 gate_lo=100 gate_hi=185 gate_jobs=24"
	const off = " gate_async=0 gate_lo=0 gate_hi=0 gate_jobs=0"
	for _, tc := range []struct {
		extra string
		ok    bool
	}{
		{"", true}, {active, true}, {off, false},
		{" gate_jobs=24", false},
		{strings.Replace(active, "190", "201", 1), false},
		{strings.Replace(active, "185", "191", 1), false},
		{strings.Replace(active, "100", "186", 1), false},
		{strings.Replace(active, "=24", "=25", 1), false},
	} {
		if _, err := parseSaraProfile(strings.Fields(base+tc.extra), "Y", 1, 7); (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
	other := strings.Replace(base, "PROFILE Y", "PROFILE I", 1)
	if _, err := parseSaraProfile(strings.Fields(other+off), "I", 1, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := parseSaraProfile(strings.Fields(other+active), "I", 1, 7); err == nil {
		t.Fatal("unexpected work in an earlier mode")
	}
	inputs := strings.NewReplacer("=265", "=505", "=264", "=503", "jobs=24", "jobs=48").Replace(base + active)
	if _, err := parseSaraProfileAt(strings.Fields(inputs), "Y", 1, 38, 12); err != nil {
		t.Fatal(err)
	}
}
