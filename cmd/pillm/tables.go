package main

import (
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"strings"
)

func tables(model string) error {
	w2 := model == "pixel-w2"
	if w2 {
		model = "pixel-a"
	}
	if model == "kin" {
		return kinHeader()
	}
	v, e := vocabulary(model)
	if e != nil {
		return e
	}
	seq, e := v.encode(v.prompt)
	if e != nil {
		return e
	}
	var b strings.Builder
	if v.width == 4 {
		fmt.Fprintln(&b, "#define PERIOD_ID", v.ids["。"])
	}
	if v.pixel {
		fmt.Fprintf(&b, "#define PIXEL_ALPHABET_CRC 0x%08xu\n", crc32.ChecksumIEEE([]byte(strings.Join(v.pieces[256:], ""))))
		fmt.Fprintln(&b, "#define OPEN_QUOTE_ID", v.ids["「"])
		fmt.Fprintln(&b, "#define CLOSE_QUOTE_ID", v.ids["」"])
	}
	if model != "ja" && model != "en" {
		dir := "ja/" + model
		if v.pixel {
			dir = "build/prepare/pixel-a"
			raw, err := os.ReadFile(dir + "/weights.bin")
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, "#define PIXEL_WEIGHT_CRC 0x%08xu\n", crc32.ChecksumIEEE(raw))
		}
		st, e := os.Stat(dir + "/weights.bin")
		if e != nil {
			return e
		}
		fmt.Fprintln(&b, "#define WM_END", len(v.pieces)+3)
		fmt.Fprintln(&b, "#define WM_BYTES", st.Size())
	}
	b.WriteString("static const int prompt[] = {1")
	for _, id := range seq {
		fmt.Fprintf(&b, ",%d", id)
	}
	fmt.Fprintf(&b, "};\nstatic const char piece[%d][%d] = {\n", v.capacity, v.slot)
	for i, p := range v.pieces {
		if v.pixel {
			fmt.Fprintf(&b, "[%d]={", i+3)
			for _, v := range []byte(p) {
				fmt.Fprintf(&b, "%d,", v)
			}
			b.WriteString("},\n")
		} else if model == "en" {
			b.WriteByte('{')
			for j, c := range []byte(p) {
				if j > 0 {
					b.WriteByte(',')
				}
				fmt.Fprint(&b, c)
			}
			b.WriteString("},\n")
		} else {
			fmt.Fprintf(&b, "[%d]=%q,\n", i+3, p)
		}
	}
	n := 112
	if v.pixel {
		n = 512
		if w2 {
			n = v.limit + 1024 // full USB input and continuation without replay
		}
	}
	if model == "en" {
		n = 512
	}
	fmt.Fprintf(&b, "};\nstatic const float rope[%d][%d] = {\n", n, v.head)
	for i := range n {
		b.WriteByte('{')
		for j := range v.head / 2 {
			if j > 0 {
				b.WriteByte(',')
			}
			x := float64(i) / math.Pow(10000, 2*float64(j)/float64(v.head))
			fmt.Fprintf(&b, "%g,%g", math.Cos(x), math.Sin(x))
		}
		b.WriteString("},\n")
	}
	b.WriteString("};\n")
	_, e = fmt.Print(b.String())
	return e
}
func fixture(model string) error {
	path := "build/" + model
	s := "ある日、小さなロボットは新しいコンピューターを組み立てました。"
	switch model {
	case "pixel-a":
		s = "雨の降る夜"
	case "en":
		path = "build"
		s = "A little robot lived in Tokyo and wanted to find a friend."
	case "ja":
		s = "ある日、小さなロボットは森の中で青い花を見つけました。"
	case "wm":
		s = "昔々、あるところに、宇宙飛行士がいました。ある日、"
	}
	data, e := promptFrame(model, s)
	if e != nil {
		return e
	}
	return os.WriteFile(path+"/frame.h", []byte(fmt.Sprintf("static const char frame[] = %q;", data)), 0644)
}
