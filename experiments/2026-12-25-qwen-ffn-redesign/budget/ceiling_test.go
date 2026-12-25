package main

import (
	"math"
	"testing"
)

func TestCeiling(t *testing.T) {
	b := bytesBySection()
	if b[0]+b[1]+b[2] != 196116480 || b[0] != 179896320 {
		t.Fatal(b)
	}
	c := readCeiling("..")
	_, transfer := c.model(3.6, 0)
	if math.Abs(transfer-196.11648/3.6*179/263) > 1e-7 {
		t.Fatal(transfer)
	}
	_, issue := c.model(math.Inf(1), 1)
	_, bound := c.model(3.6, 1)
	if bound <= issue || bound <= transfer || bound >= issue+transfer {
		t.Fatal(issue, transfer, bound)
	}
}

func TestSpanProfile(t *testing.T) {
	c := spanProfile("..")
	if c.issue[0][0] != float64(layers*(2*37314+36214))/issuesPerMS || c.issue[1][0] != float64(layers*(2*58881+54926))/issuesPerMS {
		t.Fatal(c.issue)
	}
	if !(c.observedMain > 0 && c.observedMain < c.mix.measuredMS()-c.nonFF) {
		t.Fatal(c)
	}
}
