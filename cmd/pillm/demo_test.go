package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLocalDemos(t *testing.T) {
	root(t)
	for _, tc := range []struct{ args, want string }{
		{"kin 本:持ち主:太郎 本:持ち主:葵 葵:親:蓮 蓮:場所:書斎 太郎:親:結衣 結衣:場所:玄関 --ask 本:持ち主:親:場所", "本:持ち主:親:場所 → 書斎\n"},
		{"mix4 鍵:持ち主:太郎 太郎:親:花子 花子:場所:台所 --ask 鍵:持ち主:親:場所", "A 台所\nB 鍵\nC 台所\nD 台所\n"},
		{"swaps さくら=緑 葵=黒 翔=赤 --swap 翔,葵 翔,さくら --ask さくら", "さくらの箱は黒。\n"},
		{"swaps さくら=緑 葵=黒 翔=赤 --swap 翔,さくら 翔,葵 --ask さくら", "さくらの箱は赤。\n"},
	} {
		var out bytes.Buffer
		if err := demo(strings.Fields(tc.args), &out); err != nil || out.String() != tc.want {
			t.Errorf("%s: got %q, %v", tc.args, out.String(), err)
		}
	}
	for _, bad := range []string{"kin 太郎:親:太郎 --ask 太郎:親", "swaps 葵=黒 葵=赤 --ask 葵", "swaps 葵=赤 --swap 葵,翔 --ask 葵", "mix4 鍵:持ち主:太郎 --ask 鍵:持ち主 --seed 44", "kin 鍵:持ち主:太郎 --ask 鍵" + strings.Repeat(":親", 8)} {
		if demo(strings.Fields(bad), new(bytes.Buffer)) == nil {
			t.Errorf("invalid demo accepted: %s", bad)
		}
	}
}
