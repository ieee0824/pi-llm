package main

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestDevInputQEMU(t *testing.T) {
	if os.Getenv("SARA_INPUT_TEST") != "1" {
		t.Skip("make test-sarashina-input")
	}
	rows := runARMFixture(t, "inputs", "cmd/pillm/testdata/inputs.c", "END", 120*time.Second, "-DSARA_QUAD_MIN=9")
	if len(rows) != 17 {
		t.Fatal(rows)
	}
	fmt.Println("batch,padded,baseline_words,within_matrix_words,within_group_words,error_count")
	for i, row := range rows[:16] {
		var n, a, b, c, errors int
		if _, e := fmt.Sscanf(row, "%x %x %x %x %x", &n, &a, &b, &c, &errors); e != nil || n != i+1 || errors != 0 {
			t.Fatalf("bad ARM replay %q: %v", row, e)
		}
		padded := n
		if n >= 9 || n%4 == 3 {
			padded = (n + 3) / 4 * 4
		} else if n > 1 {
			padded = (n + 1) / 2 * 2
		}
		// 24 layers. Eight D-wide inputs then the two slices of F.
		// The vocabulary projection only consumes the last token.
		full := 24*padded*(8*1280+4480) + 25*1280
		wantB := full - (24*2*padded+24)*1280
		wantC := full - (24*5*padded+24)*1280
		if a != full || b != wantB || c != wantC || b*100 > a*85 || c*100 > a*65 || c >= b {
			t.Fatal(row, full, wantB, wantC)
		}
		fmt.Printf("%d,%d,%d,%d,%d,%d\n", n, padded, a, b, c, errors)
	}
}
