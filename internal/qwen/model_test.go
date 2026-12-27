package qwen

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLayoutCoverage(t *testing.T) {
	if Size != 309012032 || Size > 296<<20 || Coder05.Size() != Size || !slices.Equal(Coder05.Layout(), Layout()) {
		t.Fatal("Pi layout changed")
	}
	for _, tc := range []struct {
		p                               Profile
		size, compact, weights, vectors int
		dimensions                      [9]uint32
	}{
		{Coder05, 309012032, 278139456, 493961216, 71552, [9]uint32{309012032, 896, 128, 4864, 24, 64, 151936, 32, 4096}},
		{Coder15, 965310528, 868837440, 1543569408, 144896, [9]uint32{965310528, 1536, 256, 8960, 28, 128, 151936, 32, 4096}},
		{Coder3, 1929527360, 1736671296, 3085697024, 241664, [9]uint32{1929527360, 2048, 256, 11008, 36, 128, 151936, 32, 4096}},
	} {
		header := tc.p.ArchiveHeader()
		if len(header) != Header || string(header[:9]) != Magic || tc.p.CompactSize() != tc.compact {
			t.Fatal(tc, header)
		}
		for i, v := range tc.dimensions {
			if got := LE.Uint32(header[12+i*4:]); got != v {
				t.Fatalf("profile %v header[%d]=%d want %d", tc.p, i, got, v)
			}
		}
		verifyLayout(t, tc.p, tc.size, tc.weights, tc.vectors)
	}
}

func verifyLayout(t *testing.T, profile Profile, size, weights, vectors int) {
	t.Helper()
	type segment struct{ start, end int }
	var all []segment
	var w, v int
	for _, a := range profile.Layout() {
		if a.Cols == 0 {
			v += a.Rows
			all = append(all, segment{a.Off, a.Off + a.Rows*4})
			continue
		}
		n := a.Rows * a.Cols
		w += n
		if a.Rows%128 != 0 || a.Cols%G != 0 || a.Off%64 != 0 || a.Scales%64 != 0 {
			t.Fatal(a)
		}
		all = append(all, segment{a.Off, a.Off + n/2}, segment{a.Scales, a.Scales + n/8})
	}
	slices.SortFunc(all, func(a, b segment) int { return a.start - b.start })
	pos := Header
	for _, s := range all {
		if s.start != pos || s.end <= pos {
			t.Fatal("gap or overlap", pos, s)
		}
		pos = s.end
	}
	if pos != size || size != profile.Size() || w != weights || w != profile.Weights() || v != vectors {
		t.Fatal(pos, w, v)
	}
}
func TestQ4Planes(t *testing.T) {
	const rows = 32
	const cols = 96
	const num = rows * cols
	a := Tensor{Rows: rows, Cols: cols, Scales: num / 2}
	b := make([]byte, num/2+num/8)
	x := make([]float32, num)
	for i := range x {
		x[i] = float32((i+i/cols)%16-8) * float32(1+i/G)
	}
	packMatrix(b, a, x, importance(nil, cols, false), true, nil)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			i := r*cols + c
			code := b[(r/16)*(cols/8)*64+(c/8)*64+(r%16)*4+c%4] >> (4 * ((c / 4) & 1)) & 15
			v := math.Float32frombits(LE.Uint32(b[a.Scales+i/G*4:])) * float32(int(code)-8)
			if v != x[i] {
				t.Fatalf("r%d c%d got %g, want %g", r, c, v, x[i])
			}
		}
	}
}
func TestCalibrationAndZero(t *testing.T) {
	var x, w Block
	for j := range w {
		w[j] = 1
	}
	s, c := fit(&x, &w, true)
	if s != 0 {
		t.Fatal(s)
	}
	for _, a := range c {
		if a != 8 {
			t.Fatal(c)
		}
	}
	for k := 1; k <= 100; k++ {
		for j := range x {
			x[j] = float32(math.Sin(float64(k+j*73)) * float64(j%9+1))
			w[j] = float32(1 + (k*j)%13)
		}
		loss := func(tune bool) float32 {
			s, a := fit(&x, &w, tune)
			var sum float32
			for j, v := range x {
				e := v - float32(int(a[j])-8)*s
				sum += w[j] * e * e
			}
			return sum
		}
		if loss(true) > loss(false)+1e-4 {
			t.Fatal(k)
		}
	}
}
func TestTokenizerReference(t *testing.T) {
	root := "../../build/asm-comparison/qwen-0.5b"
	if _, e := os.Stat(filepath.Join(root, "tokenizer.json")); os.IsNotExist(e) {
		t.Skip("make qwen-fetch")
	}
	tok, e := OpenTokenizer(root)
	if e != nil {
		t.Fatal(e)
	}
	if len(tok.text) != 151665 {
		t.Fatal(len(tok.text))
	}
	ids := tok.Prompt("x86 asmで'Hello World!'を出力するプログラムを書いて")
	if len(ids) != 45 || !slices.Equal(ids[24:40], []int{87, 23, 21, 32828, 16161, 6, 9707, 4337, 31383, 29412, 20221, 47534, 53826, 141455, 29412, 133686}) {
		t.Fatal(ids)
	}
	if !slices.Equal(tok.Prompt("か\u3099"), tok.Prompt("が")) {
		t.Fatal("NFC")
	}
	for _, s := range []string{"\n\nbyte\t 🐈  !\n   print(\"猫\")", "we're\n\r I'LL in １２３", "<|im_end|>", "  🚀Unicode\u3000テスト。"} {
		if tok.Decode(tok.Encode(s)) != s {
			t.Fatal("bad round trip", s)
		}
		t.Logf("%q %v", s, tok.Prompt(s)[23:len(tok.Prompt(s))-5])
	}
}
