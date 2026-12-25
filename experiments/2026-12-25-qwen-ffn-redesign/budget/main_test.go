package main

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func TestBudget(t *testing.T) {
	r := load("..", "../../2026-12-25-qwen-end-to-end/results", []string{"round.tsv", "fast.tsv"})
	c := r.timings["read2"]
	if c != (counts{76, 103, 84, 263, 21854308}) || r.ffnUS != 15974576 {
		t.Fatal(c, r.ffnUS)
	}
	p := r.variant("cont", "cont1", "cont2")
	if p.one.steps != 2354688 || p.two.steps != 3907224 || p.one.rewind != 1248 || p.two.rewind != 1248 {
		t.Fatal(p)
	}
	if p.one.tmu*12*16*4 != 179896320 || r.delta(c, r.old) != 0 {
		t.Fatal("read volume")
	}
	d := r.delta(c, p)
	if math.Abs(d-5.82007) > 0.000005 || math.Abs(c.measuredMS()-target-16.42956) > 0.000005 {
		t.Fatal("issue budget", d)
	}
	var b bytes.Buffer
	r.write(&b, []program{p}, true)
	if strings.Count(b.String(), "\n") != 7 || !strings.Contains(b.String(), "12.94060\t13.70456\t14.56438\t1.99398") {
		t.Fatal(b.String())
	}
}

func TestEndCostsAndTraffic(t *testing.T) {
	r := load("..", "../../2026-12-25-qwen-end-to-end/results", strings.Split(sources, ","))
	c := r.timings["read2"]
	ends := r.ends("..")
	if p := ends[0]; p.one.steps != 2155176 || p.two.steps != 3734040 || p.endSavings != (1035+1830)*24 || math.Abs(r.delta(c, p)-7.85217) > 0.000005 {
		t.Fatal(p)
	}
	if p := ends[1]; p.name != "wave89-ahead" || p.extraBytes != 5541888 || p.endSavings != (1035+19674-14860)*24 {
		t.Fatal(p)
	}
	var b bytes.Buffer
	r.traffic(&b, ends)
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 49 || !strings.HasSuffix(lines[24], "\t15.00858") || !strings.Contains(lines[1], "\t30.37628\t4.03074\t") {
		t.Fatal(lines[1], lines[24])
	}
	for i := 1; i < len(lines); i++ {
		if i%8 == 1 {
			continue
		}
		prev, cur := strings.Split(lines[i-1], "\t"), strings.Split(lines[i], "\t")
		if (fields{"x": cur[10]}).f("x") < (fields{"x": prev[10]}).f("x") {
			t.Fatal("bandwidth monotonicity")
		}
	}
}
