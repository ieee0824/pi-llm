package main

import (
	"testing"
)

func TestWindow(t *testing.T) {
	// The first token's time and bytes belong to the prefill interval.
	for _, c := range []struct {
		name, second, third, want string
		points, cells, partial    int
	}{
		{"join", "\xe7\x8c", "\xaba\n", "猫a\n", 3, 3, 0},
		{"clip", "\x8c\xab。", "s\xe7\x8c", "。s", 2, 3, 4},
		{"empty", "", "", "", 0, 0, 0},
		{"space", " text", "!", " text!", 6, 6, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := &trial{first: 1000, seq: []token{{piece: []byte("omit"), time: 1000}, {piece: []byte(c.second), time: 1300}, {piece: []byte(c.third), time: 1800}, {piece: []byte("ignore"), time: 2400}}}
			s, d, b := window(q, 3)
			if s.n != 2 || s.us != 800 || s.bytes != len(c.second+c.third) || d != c.partial || s.chars != c.points || s.cols != c.cells || string(b) != c.want {
				t.Fatalf("%+v dropped=%d text=%q", s, d, b)
			}
		})
	}
}
