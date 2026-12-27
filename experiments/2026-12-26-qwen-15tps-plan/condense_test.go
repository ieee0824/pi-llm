//go:build ignore

package qpu

import (
	"fmt"
	"os"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Keep the two program inputs separate. The new one's correction comes
// from a packed stream while the original one is computed in the kernel.
func TestCondense(t *testing.T) {
	verifyStreams(t, "condense", true, 1)
}

func TestDualPrepared(t *testing.T) {
	for _, name := range []string{"dual1", "dual4"} {
		verifyStreams(t, name, true, 1)
	}
}

func TestAhead8(t *testing.T) {
	d := readPayload(t)
	baseline := mode{name: "flow1", code: program(t, "gemv4qwenflow1"), contiguous: true}
	extra := mode{name: "ahead8", code: program(t, "gemv4qwenahead8"), contiguous: true}
	if len(extra.code)*8 > 4096 {
		t.Fatal("program size")
	}
	num, req, steps0, steps1 := 0, 0, 0, 0
	for l := range q.L {
		for id := range 192 {
			if os.Getenv("QUICK") == "yes" && !(l == 0 || l == 23) {
				continue
			}
			// The contiguous flag checks request order only. The fixture
			// keeps the existing plane stride of 768 bytes between reads.
			f := fixture(d.b, d.matrix(l, 2), 768, id, 1, d.x[l][2], false, false, false, false, false)
			want, c0 := executeRow(t, f, baseline, id)
			got, c1 := executeRow(t, f, extra, id)
			if !slices.Equal(want, got) || len(got) != 4 || len(f.weights) != 20*152 {
				t.Fatalf("L%d id=%d got %08x want %08x", l, id, got, want)
			}
			num += len(got)
			req += len(f.weights)
			steps0 = max(steps0, c0.steps)
			steps1 = max(steps1, c1.steps)
		}
	}
	fmt.Printf("ahead8 outputs=%d reads=%d code=%dB issues=%d->%d mismatch=0\n", num, req, 8*len(extra.code), steps0, steps1)
}
func TestDuplex(t *testing.T) {
	for _, name := range []string{"alternate", "halves"} {
		verifyStreams(t, name, false, 1)
	}
}
func TestDuplexPair(t *testing.T) {
	for _, name := range []string{"alternate2", "halves2"} {
		verifyStreams(t, name, true, 2)
	}
}
func verifyStreams(t *testing.T, name string, prepared bool, width int) {
	d := readPayload(t)
	normal := fmt.Sprint("span", width)
	base := mode{name: normal, code: program(t, "gemv4qwen"+normal), prepared: width == 2}
	test := mode{name: name, code: program(t, "gemv4qwen"+name), contiguous: true, prepared: prepared}
	if len(test.code)*8 > 4096 {
		t.Fatal("program size")
	}
	num, req, steps0, steps1 := 0, 0, 0, 0
	for l := range q.L {
		if os.Getenv("QUICK") == "yes" && l != 0 && l != 23 {
			continue
		}
		for p := range 2 {
			for id := range 192 {
				if os.Getenv("QUICK") == "yes" && id%16 != 0 && id%16 != 15 {
					continue
				}
				f := func(pack bool) data {
					return fixture(d.b, d.matrix(l, p), 4608, id, width, d.x[l][p], pack, false, false, false, true)
				}
				raw, packed := f(width == 2), f(prepared)
				if !slices.Equal(raw.weights, packed.weights) || !slices.Equal(raw.results, packed.results) {
					t.Fatal("address set")
				}
				want, c0 := executeRow(t, raw, base, id)
				got, c1 := executeRow(t, packed, test, id)
				if !slices.Equal(want, got) {
					t.Fatalf("L%d p=%d id=%d got %08x want %08x", l, p, id, got, want)
				}
				num += len(got)
				req += len(raw.weights)
				steps0 = max(steps0, c0.steps)
				steps1 = max(steps1, c1.steps)
			}
		}
	}
	fmt.Printf("%s outputs=%d reads=%d code=%dB issues=%d->%d mismatch=0\n", name, num, req, 8*len(test.code), steps0, steps1)
}
