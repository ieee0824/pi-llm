package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestStreamPieces(t *testing.T) {
	var p saraPieces
	var out bytes.Buffer
	ids := []int{242, 144, 145, 420, 2}
	for i, hex := range []string{"e3", "81", "82", "e38184", "-"} {
		line := fmt.Sprintf("PIECE %d %d %s", i+1, ids[i], hex)
		if err := p.accept(&out, strings.Fields(line), ids[:i+1]); err != nil {
			t.Fatal(err)
		}
		want := []string{"", "", "あ", "あい", "あい"}[i]
		if out.String() != want {
			t.Fatalf("expected %q after piece %d, got %q", want, i, out.String())
		}
	}
	if p.verify(&out, 5, "あい") != nil || p.verify(&out, 5, "あう") == nil || p.verify(&out, 4, "あい") == nil {
		t.Fatal("final text check")
	}
	for _, body := range []string{"\xe3\x81", "\xff\xfe", "あ\xff\xfeい", "\xe3\x82\x7f", "\n\t\\\r\x1b[2J\u202e", "😀猫　A"} {
		p = saraPieces{}
		out.Reset()
		var stream []int
		for i, c := range []byte(body) {
			id := int(c) + 15
			stream = append(stream, id)
			e := p.accept(&out, strings.Fields(fmt.Sprintf("PIECE %d %d %02x", i+1, id, c)), stream)
			if e != nil {
				t.Fatal(e)
			}
		}
		if p.verify(&out, len(stream), body) != nil || out.String() != saraTerminal(strings.ToValidUTF8(body, "�")) || strings.ContainsAny(out.String(), "\x1b\r\u202e") {
			t.Fatal(body, out.String())
		}
	}
}

func TestStreamPrefillProgress(t *testing.T) {
	for _, tc := range []struct {
		n, reuse int
		trace    bool
		want     []string
	}{
		{4, 0, false, nil}, {16, 0, false, nil}, {17, 0, false, []string{"16/17"}},
		{33, 0, false, []string{"16/33", "32/33"}},
		{37, 17, false, []string{"33/37"}},
		{37, 35, false, nil}, {37, 17, true, nil},
	} {
		var body, out, sent bytes.Buffer
		fmt.Fprintf(&body, "pi-llm / sarashina2.2 SFM2\nINPUT 9%s 2 8\n", strings.Repeat(" 500", tc.n-3))
		frame := ":~2 猫\n"
		if tc.reuse > 0 {
			frame = ":~@00000000000000012 猫\n"
			fmt.Fprintf(&body, "PREFIX %d\n", tc.reuse)
		}
		pos := tc.reuse
		for j := 0; j < 2; j++ {
			for pos < tc.n+j {
				pos = min(pos+16, tc.n+j)
				for l := 6; l <= 24; l += 6 {
					fmt.Fprintf(&body, "LAYER %d %d\n", pos, l)
				}
			}
			fmt.Fprintf(&body, "TOKEN %d 666 3f800000 3 3e800000 %d\nPIECE %d 666 e78cab\n", j+1, (j+1)*50000, j+1)
		}
		fmt.Fprint(&body, "TEXT 猫猫\nSTATS tokens=2 eos=0 first_us=50000 decode_us=50000 total_us=100000 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=1 load_us=123\n[done]\n")
		d := device{&sent, bufio.NewReader(&body)}
		result, err := d.saraGenerate(frame, &out, tc.trace)
		if err != nil || result.text != "猫猫" || strings.Count(out.String(), "猫猫") != 1 && !tc.trace || strings.Count(out.String(), "トークンを処理しました。") != len(tc.want) {
			t.Fatal(tc, err, out.String())
		}
		for _, w := range tc.want {
			if !strings.Contains(out.String(), "入力 "+w+"トークンを処理しました。") {
				t.Fatal(tc, out.String())
			}
		}
	}
}

func TestPieceRejections(t *testing.T) {
	for _, tc := range []struct {
		id   int
		line string
	}{
		{2, "PIECE 1 2 00"},
		{200, "PIECE 1 200 ab"},
		{3, "PIECE 1 3 -"},
		{700, "PIECE 1 700 xyz"},
		{1000, "PIECE 2 1000 31"},
		{5, "PIECE 1 4 1234"},
		{5, "PIECE 1 5 " + strings.Repeat("00", 25)},
	} {
		var p saraPieces
		if err := p.accept(io.Discard, strings.Fields(tc.line), []int{tc.id}); err == nil {
			t.Fatal("accepted", tc.line)
		}
	}
}

func TestSarashinaLongLine(t *testing.T) {
	v := strings.Repeat("猫", 20_000)
	r := bufio.NewReaderSize(strings.NewReader("TEXT "+v+"\r\n[done]\n"), 64)
	got, e := saraReadLine(r)
	if e != nil || got != "TEXT "+v {
		t.Fatal(len(got), e)
	}
	if got, e = saraReadLine(r); e != nil || got != "[done]" {
		t.Fatal(got, e)
	}
	for _, bad := range []string{strings.Repeat("a", saraLineLimit) + "\n", "unterminated"} {
		if _, err := saraReadLine(bufio.NewReader(strings.NewReader(bad))); err == nil {
			t.Fatal("bad line accepted")
		}
	}
}

func TestDevChat(t *testing.T) {
	var w bytes.Buffer
	var sent []string
	input := "\n   \n猫\n/length 0\n/length 31\n" + strings.Repeat("x", 4097) + "\n雪\n/quit\n送らない\n"
	if err := devChat(strings.NewReader(input), &w, 24, func(f string) error { sent = append(sent, f); return nil }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(sent, "") != ":24 猫\n:31 雪\n" {
		t.Fatal(sent)
	}
	if err := devChat(strings.NewReader("猫\n"), io.Discard, 8, func(string) error { return io.ErrClosedPipe }); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"9"}, {"--length", "0"}, {"--length", "1021"}, {"--length"}, {"bad", "4"}} {
		if _, e := chatLength(bad); e == nil {
			t.Fatal("invalid chat limit", bad)
		}
	}
}

func TestDevStreamWire(t *testing.T) {
	const capabilities = "DEV caps M 1 1c000000 q4x16 0 3501655 310373568 61242368 e6d9b407\n"
	const profile = "frames=265 unpack=88000 embed=500 cpu=0 prep=10000 wait=300000 collect=20000 gpu_lo=350000 gpu_hi=360000 overlap_lo=50000 overlap_hi=60000 calls=265 ahead=264 v3d=300000000"
	var body strings.Builder
	body.WriteString("pi-llm / sarashina2.2 SFM2\nINPUT 9 500 2 8\n")
	for i, item := range []struct {
		id    int
		piece string
	}{{242, "e3"}, {144, "81"}, {145, "82"}, {666, "e78cab0a"}, {2, "-"}} {
		for layer := 6; layer <= 24; layer += 6 {
			fmt.Fprintf(&body, "LAYER %d %d\n", 4+i, layer)
		}
		fmt.Fprintf(&body, "PROFILE M %d %s\nTOKEN %d %d 3f800000 3 3e800000 %d\nPIECE %d %d %s\n", i+1, profile, i+1, item.id, (i+1)*750000, i+1, item.id, item.piece)
	}
	body.WriteString("TEXT あ猫\\x0a\nSTATS tokens=5 eos=1 first_us=750000 decode_us=3000000 total_us=3750000 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=0 load_us=0\n[done]\n")
	src := body.String()
	for i, reply := range []string{src,
		strings.Replace(src, "PIECE 2 144 81\n", "", 1),
		strings.Replace(src, "PIECE 5 2 -", "PIECE 4 2 -", 1),
		strings.Replace(src, "TEXT あ猫", "TEXT あ犬", 1),
		strings.Replace(src, "PIECE 1 242 e3", "PIECE 1 242 e3\nPIECE 1 242 e3", 1),
	} {
		var sent, out bytes.Buffer
		r := "Pi-LLM ready sara-dev5 ready 96b9bf49\n" + devTestInfo + "\n" + capabilities + reply
		d := device{&sent, bufio.NewReader(strings.NewReader(r))}
		err := d.devAsk(&out, ":20 猫\n")
		if (err == nil) != (i == 0) || sent.String() != "!:dev info\n:dev caps\n:~M20 猫\n" {
			t.Fatal(i, err, sent.String())
		}
		if i == 0 && (strings.Count(out.String(), "あ猫\n") != 1 || !strings.Contains(out.String(), "decode 1.33333 tok/s")) {
			t.Fatal(out.String())
		}
	}
}

func TestLegacyDev5TraceNoPieces(t *testing.T) {
	const noStream = "pi-llm / sarashina2.2 SFM2\nINPUT 9 500 2 8\nLAYER 4 6\nLAYER 4 12\nLAYER 4 18\nLAYER 4 24\nTOKEN 1 666 3f800000 3 3e800000 3000000\nTEXT 猫\nSTATS tokens=1 eos=0 first_us=3000000 decode_us=0 total_us=3000000 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=1 load_us=123\n[done]\n"
	for i, v := range []string{noStream, strings.Replace(noStream, "TEXT 猫", "PIECE 1 666 e78cab\nTEXT 猫", 1)} {
		var sent bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(v))}
		_, err := d.saraGenerate(":1 猫\n", io.Discard, true)
		if (err == nil) != (i == 0) {
			t.Fatal(i, err)
		}
	}
}

func TestDevChatCanContinueAfterContextLimit(t *testing.T) {
	const banner = "pi-llm / sarashina2.2 SFM2\n"
	const rejection = "ERROR context\n[done]\n"
	send := func(body string) error {
		d := device{new(bytes.Buffer), bufio.NewReader(strings.NewReader(banner + body))}
		_, err := d.saraGenerate(":~X1020 日本の首都はどこですか。\n", io.Discard, false)
		return err
	}
	for _, body := range []string{"ERROR context\n", "FAULT qpu\n" + rejection, "INPUT 9 500 2 8\n" + rejection,
		"ERROR context\n[done] more\n", "ERROR dropped\n[done]\n"} {
		if e := send(body); e == nil || errors.Is(e, errSaraContext) {
			t.Fatalf("unsafe to continue on %q: %v", body, e)
		}
	}
	var out bytes.Buffer
	var calls int
	err := devChat(strings.NewReader("日本の首都はどこですか。\n/length 6\n猫\n/quit\n"), &out, 1020, func(frame string) error {
		calls++
		if calls == 1 {
			return send(rejection)
		}
		if frame != ":6 猫\n" {
			t.Fatal(frame)
		}
		return nil
	})
	if err != nil || calls != 2 || !strings.Contains(out.String(), "1,024トークン") {
		t.Fatal(err, calls, out.String())
	}
}
