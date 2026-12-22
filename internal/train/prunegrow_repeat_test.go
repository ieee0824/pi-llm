package train

import (
	"slices"
	"strings"
	"testing"
)

// Look only at the generated suffix, not the prompt. A single character
// needs six copies, so punctuation triplets do not count as cycles.
func pgPeriod(v []rune) (period, extent int) {
	n := len(v)
	for p := 1; p <= 16 && p*3 <= n; p++ {
		start := n - p
		for start > 0 && v[start-1] == v[start+p-1] {
			start--
		}
		if n-start >= max(6, p*3) {
			return p, n - start
		}
	}
	return 0, 0
}

func pgDuplicates(v []rune, n int) int {
	if len(v) < n {
		return 0
	}
	windows := make(map[string]bool, len(v)-n+1)
	for i := 0; i+n <= len(v); i++ {
		windows[string(v[i:i+n])] = true
	}
	return len(v) - n + 1 - len(windows)
}

type pgRepeat struct {
	Count, Cycles, Single, Dup2, Dup4 int
}

func (r *pgRepeat) add(v []rune) {
	p, _ := pgPeriod(v)
	r.Count++
	if p != 0 {
		r.Cycles++
	}
	if p == 1 {
		r.Single++
	}
	r.Dup2 += pgDuplicates(v, 2)
	r.Dup4 += pgDuplicates(v, 4)
}

func TestPruneGrowCycles(t *testing.T) {
	for _, test := range []struct {
		s    string
		p, n int
	}{
		{"", 0, 0}, {"あああ", 0, 0}, {"。。。。。", 0, 0}, {"。。。。。。", 1, 6},
		{"猫は猫は猫は猫", 2, 7}, {"あの一つの一つの一つ", 3, 9},
		{"本を読む本を読む本を読む。", 0, 0}, {"村にいた村にいた村にいた", 4, 12},
		{strings.Repeat("あいうえおかきくけこさしすせそた", 3), 16, 48},
		{strings.Repeat("あいうえおかきくけこさしすせそたち", 3), 0, 0},
	} {
		if p, n := pgPeriod([]rune(test.s)); p != test.p || n != test.n {
			t.Fatal(test, p, n)
		}
	}
	if pgDuplicates([]rune("猫は猫は猫は"), 2) != 3 || pgDuplicates([]rune("猫は猫は猫は"), 4) != 1 {
		t.Fatal("overlapping repeats")
	}
	// Exhaustive binary strings, against a definition based on explicit
	// copies instead of a backwards scan.
	for n := 0; n <= 14; n++ {
		for pattern := 0; pattern < 1<<n; pattern++ {
			x := make([]rune, n)
			for i := range x {
				x[i] = '犬' + rune(pattern>>i&1)
			}
			want := 0
			for d := 1; d*3 <= n; d++ {
				k := 3
				if d == 1 {
					k = 6
				}
				if n >= d*k && slices.Equal(x[n-d*k:], slices.Repeat(x[n-d:], k)) {
					want = d
					break
				}
			}
			if got, _ := pgPeriod(x); got != want {
				t.Fatal(string(x), got, want)
			}
		}
	}
}
