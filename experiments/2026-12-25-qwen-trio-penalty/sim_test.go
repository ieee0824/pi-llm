package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func sim(t *testing.T, path string, k int) []record {
	t.Helper()
	data := readFile(path)
	if !strings.Contains(data, "QEMU ready  image=616d01b8 model=be34a60c layout=qw41\n") ||
		!strings.Contains(data, fmt.Sprintf("repeat_x100=%d ", k)) || !strings.Contains(data, "[done]\nRESULT ") {
		t.Fatalf("invalid QEMU control run %s", path)
	}
	return scoreRecords(t, data)
}

func scoreRecords(t *testing.T, data string) []record {
	t.Helper()
	var rows []record
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, "TOKEN ") {
			f := strings.Fields(line)
			if len(f) != 7 || number(f[1]) != len(rows)+1 || !finite(f[3]) || !finite(f[5]) {
				t.Fatal(line)
			}
			rows = append(rows, record{number(f[2]), number(f[4]), f[3], f[5]})
		}
	}
	return rows
}

func TestQEMUUnrelatedPrefix(t *testing.T) {
	a, b := sim(t, "sim/qemu-1.00.log", 100), sim(t, "sim/qemu-1.20.log", 120)
	if len(a) != 10 || !slices.Equal(a, b) {
		t.Fatalf("mismatched non-repeating output %v %v", a, b)
	}
}

func TestQEMURepeatedDigit(t *testing.T) {
	a, b := sim(t, "sim/ones-1.00.log", 100), sim(t, "sim/ones-1.20.log", 120)
	checkDigit(t, a, b)
}

// Reuse the input KV, never the last request's output mask.
func TestQEMUReuseResetsPenalty(t *testing.T) {
	want := sim(t, "sim/ones-1.20.log", 120)
	parts := strings.Split(readFile("sim/reuse.log"), "pi-llm / qwen2.5-coder 0.5B QW41\n")
	if len(parts) != 3 || !strings.Contains(parts[0], "image=616d01b8 model=be34a60c") {
		t.Fatal("missing QEMU replies")
	}
	for i, prefix := range []string{"PREFIX 0\n", "PREFIX 38\n"} {
		out := parts[i+1]
		if !strings.Contains(out, prefix) || !strings.Contains(out, "repeat_x100=120 repeat_n=4 ") ||
			!strings.Contains(out, "[done]\nRESULT tokens=7 ") || !slices.Equal(scoreRecords(t, out), want) {
			t.Fatalf("unexpected result for request %d", i+1)
		}
	}
}

func checkDigit(t *testing.T, a, b []record) {
	t.Helper()
	if len(a) != 7 || len(b) != 7 {
		t.Fatal(a, b)
	}
	for i, r := range a {
		if r.id != 16 {
			t.Fatal(r)
		}
		// The prompt contains ten 1's already. Only the generated
		// prefix counts. A 4-gram cannot be repeated before step 5.
		if i >= 4 {
			raw, _ := strconv.ParseUint(r.score, 16, 32)
			score := math.Float32frombits(uint32(raw))
			r.score = fmt.Sprintf("%08x", math.Float32bits(score/float32(1.2)))
		}
		if r != b[i] {
			t.Fatalf("position %d: want %v, got %v", i+1, r, b[i])
		}
	}
}
