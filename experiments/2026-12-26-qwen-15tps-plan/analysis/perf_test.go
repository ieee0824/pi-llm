//go:build ignore

package main

import (
	"fmt"
	"testing"
)

func TestForwardBytes(t *testing.T) {
	if forwardBytes(len(widthSlot)) != 196116480 || forwardBytes(1) != 61931520 ||
		forwardBytes(0) != 2*256*896*15 || forwardBytes(4) != 768*4864*15 {
		t.Fatal("wrong QW41 payload")
	}
}

func TestWidthJobs(t *testing.T) {
	g := statsGroup{answers: 1, s: map[string]int{"tokens": 11, "verified": 2, "proposed": 5}}
	if widthCount(g, 1) != 3 || widthCount(g, 2) != 5 {
		t.Fatal("wrong call counts")
	}
	s := map[string]int{}
	for j, v := range []int{72, 1, 2, 3, 4, 5, 6, 7, 8, 0} {
		s[fmt.Sprintf("w0_10_%d", j)] = v
	}
	if v := widthJobs(s, 1, 10, 3); v[4] != 4 || v[9] != 0 {
		t.Fatal(v)
	}
	for _, field := range []string{"w0_10_9", "w0_10_3", "w0_10_0"} {
		func() {
			before := s[field]
			defer func() {
				s[field] = before
				if recover() == nil {
					t.Errorf("accepted incomplete counters: %s", field)
				}
			}()
			if field == "w0_10_9" {
				delete(s, field)
			} else {
				s[field] = 0
			}
			widthJobs(s, 1, 10, 3)
		}()
	}
}
