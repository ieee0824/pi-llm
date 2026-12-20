package train

import (
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"unicode/utf8"
)

func TestCharacterHits(t *testing.T) {
	for _, mode := range []string{"A", "C", "D"} {
		c := codec(mode, "猫")
		n := 8
		if mode == "A" {
			n = 6
		}
		hits := make([]bool, n)
		for i := range hits {
			hits[i] = true
		}
		for _, j := range []int{0, n - 1} {
			hits[j] = false
			got, err := characterHits(c, "A猫😀", hits)
			if err != nil || got != 2 {
				t.Fatal(mode, got, err)
			}
			hits[j] = true
		}
		if _, err := characterHits(c, "A猫😀", hits[:n-1]); err == nil {
			t.Fatal("accepted missing prediction")
		}
	}
}

func TestRepeatedTriples(t *testing.T) {
	for _, tt := range []struct {
		b          string
		dup, total int
	}{
		{"ののののの", 2, 3}, {"猫と犬", 0, 1}, {"猫と\xff犬が", 0, 0}, {"猫と犬\xff猫と犬", 1, 2}, {"らら", 0, 0},
	} {
		a, b := repeatedTriples([]byte(tt.b))
		if a != tt.dup || b != tt.total {
			t.Fatal(tt.b, a, b)
		}
	}
}

func TestPixelDisjointWindows(t *testing.T) {
	text := make([]rune, 512)
	for i := range text {
		text[i] = rune(0x4e00 + i)
	}
	books := [][]rune{text}
	spans := [][]bool{make([]bool, len(text))}
	rng := rand.New(rand.NewPCG(1, 2))
	seen := map[string]bool{}
	if _, err := drawWindows(rng, books, 6, seen, spans, false); err != nil {
		t.Fatal(err)
	}
	before := slices.Clone(spans[0])
	test, err := drawWindows(rng, books, 8, seen, spans, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range test {
		for _, r := range s {
			i := r - 0x4e00
			if before[i] {
				t.Fatal("overlapping test span")
			}
			before[i] = true
		}
	}
	if !slices.Equal(before, spans[0]) {
		t.Fatal("occupied positions diverged")
	}
}

func TestPixelLongSplit(t *testing.T) {
	if os.Getenv("PILLM_CHECK_SPLIT") == "" {
		t.Skip("requires prepared books")
	}
	t.Chdir("../..")
	var windows []string
	alpha, train, dev, err := pixelSplit(&windows)
	if err != nil {
		t.Fatal(err)
	}
	c := codec("A", alpha)
	seen := map[string]bool{}
	for _, group := range [][]string{train, dev, windows} {
		unknown, mixed := 0, 0
		for _, s := range group {
			if seen[s] {
				t.Fatal("duplicate window")
			}
			seen[s] = true
			if len(c.encode(s[:3])) != 1 {
				unknown++
			}
			for _, r := range s {
				if utf8.RuneLen(r) != 3 {
					mixed++
					break
				}
			}
		}
		t.Log(len(group), unknown, mixed)
	}
	if len(train) != 4096 || len(dev) != 128 || len(windows) != 256 {
		t.Fatal("wrong split sizes")
	}
}
