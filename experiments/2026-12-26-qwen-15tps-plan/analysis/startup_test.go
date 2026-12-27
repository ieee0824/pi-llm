//go:build ignore

package main

import (
	"strings"
	"testing"
)

func TestFreshBoot(t *testing.T) {
	const raw = `kernel bytes=7123 resume=0
kernel 7123/7123 100.00% elapsed=0.005s 1.45 MB/s sent=7123 reused=0
model reused, 0 bytes sent
source=ram image_crc=616d01b8 model_bytes=309012032 model_crc=be34a60c valid=true phase=idle kernel_at=0 model_at=0
RAM ready
update_total_us=340
`
	if bootTime(raw, "616d01b8", "test") != 340 {
		t.Fatal("wrong interval")
	}
	for _, key := range []string{"RAM ready", "616d01b8", "sent=7123", "resume=0", "model reused", "update_total_us="} {
		expectReject(t, func() { bootTime(strings.Replace(raw, key, "invalid", 1), "616d01b8", "bad") })
	}
}

func TestWarmBanner(t *testing.T) {
	const raw = gpuCheck + "Qwen GPU照合 13472点、最大誤差 |差|/(1+|参照|) = 5.5e-06\npi-llm"
	if afterCheck(raw, "test") != "pi-llm" {
		t.Fatal("header changed")
	}
	for _, bad := range []string{"nan", "-1.5", "0.00021", "5e-6x", ""} {
		expectReject(t, func() { afterCheck(strings.Replace(raw, "5.5e-06", bad, 1), "bad") })
	}
	expectReject(t, func() { afterCheck(strings.Replace(raw, "13472", "128", 1), "bad") })
}

func TestStartupTiming(t *testing.T) {
	r := func(block string, load int) sample {
		return sample{block: block, answer: answer{s: map[string]int{"load_us": load, "search_build_us": 20, "total_us": 222}}}
	}
	one := r("a", 50)
	two := r("b", 70)
	a := startupCost([]sample{one, one, two, two})
	if a.boots != 2 || a.answers != 4 || a.load != 120 || a.index != 40 || a.responses != 888 {
		t.Fatal(a)
	}
	expectReject(t, func() { startupCost([]sample{one, r("a", 51)}) })
	expectReject(t, func() { startupCost([]sample{r("x", 0)}) })
	expectReject(t, func() { a.recoveredAt(startupCost([]sample{two})) })
	for _, test := range []struct {
		setup, saved int
		want         string
	}{
		{10, 2, "10"}, {11, 2, "11"}, {11, 3, "8"}, {-10, 3, "0"}, {10, 0, "NA"}, {-10, -1, "NA"},
	} {
		b := a
		b.index += test.setup
		b.responses -= test.saved
		if got := a.recoveredAt(b); got != test.want {
			t.Fatalf("%v got %v", test, got)
		}
	}
}
