package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type prefixTrial struct {
	saraResult
	scores []string
	raw    string
}

func prefixRequest(t *testing.T, d *device, mode string, length int, marker, prompt string) prefixTrial {
	t.Helper()
	var log bytes.Buffer
	r, err := d.saraGenerate(fmt.Sprintf(":~%s%s%d %s\n", marker, mode, length, prompt), &log, true)
	if err != nil {
		t.Fatalf("prefix request: %v\n%s", err, log.String())
	}
	p := prefixTrial{saraResult: r, raw: log.String()}
	for _, line := range strings.Split(p.raw, "\n") {
		if strings.HasPrefix(line, "TOKEN ") {
			// Top two IDs and the exact float32 bit patterns for both.
			p.scores = append(p.scores, strings.Join(strings.Fields(line)[2:6], " "))
		}
	}
	if len(p.scores) != len(r.ids) {
		t.Fatal("missing prediction data")
	}
	return p
}

func (p prefixTrial) same(t *testing.T, other prefixTrial) {
	t.Helper()
	if !slices.Equal(p.inputs, other.inputs) || !slices.Equal(p.scores, other.scores) || p.text != other.text {
		t.Fatalf("prefix changed result\n%s\n%s", p.raw, other.raw)
	}
}

func commonInput(a, b []int) int {
	n := 0
	for n < len(a) && n+1 < len(b) && a[n] == b[n] {
		n++
	}
	if n < 2 {
		return 0
	}
	return n
}

func testDevPrefixQEMU(t *testing.T, d *device) {
	t.Helper()
	const prompt = "日本の首都はどこですか。"
	const edit = prompt + "短く答えてください。"
	const session = "@1234567890abcdef"
	ask := func(key, prompt string) prefixTrial {
		t.Helper()
		return prefixRequest(t, d, "F", 2, key, prompt)
	}
	base := ask(session, prompt)
	status, err := d.devWait(&bytes.Buffer{})
	if err != nil || !status.prefix {
		t.Fatal(status, err)
	}
	if _, err = d.devCapabilities(status); err != nil {
		t.Fatal(err)
	}
	repeat := ask(session, prompt)
	repeat.same(t, base)
	edited := ask(session, edit)
	const other = "@1111111111111111"
	isolated := ask(other, edit)
	var recovered prefixTrial
	var out bytes.Buffer
	// Force an over-limit rejection before any computation. Simulate
	// shortening the response in the same interactive session.
	err = devChat(strings.NewReader(edit+"\n/length 2\n"+edit+"\n/quit\n"), &out, 1020, func(frame string) error {
		if strings.HasPrefix(frame, ":1020 ") {
			_, err := d.saraGenerate(":~"+other+"F"+frame[1:], &out, false)
			return err
		}
		if frame != ":2 "+edit+"\n" {
			t.Fatal(frame)
		}
		recovered = ask(other, edit)
		return nil
	})
	if err != nil || recovered.reused != 0 || !strings.Contains(out.String(), "1,024トークン") {
		t.Fatal("context error recovery", err, recovered.reused, out.String())
	}
	recovered.same(t, isolated)
	fmt.Println("PASS over-limit request cleared reuse and chat resumed with a shorter length")
	cold := ask("", edit)
	edited.same(t, cold)
	isolated.same(t, cold)
	if base.reused != 0 || repeat.reused != len(base.inputs)-1 || edited.reused < 2 ||
		edited.reused != commonInput(base.inputs, edited.inputs) || isolated.reused != 0 || cold.reused != 0 {
		t.Fatal("invalid reuse", base.reused, repeat.reused, edited.reused, isolated.reused, cold.reused)
	}
	fmt.Printf("PASS prefix repeat %d/%d edit %d/%d isolated %d, top two IDs and both scores matched\n", repeat.reused, len(repeat.inputs), edited.reused, len(edited.inputs), isolated.reused)
}

func TestDevChatOptions(t *testing.T) {
	for _, s := range []string{"--ram --reuse --length 7", "--reuse --ram --length 7", "--length 7 --ram --reuse"} {
		o, err := chatOptions(strings.Fields(s))
		if o != (devChatOptions{limit: 7, ram: true, reuse: true}) || err != nil {
			t.Fatal(s, o, err)
		}
	}
	for _, s := range []string{"--length", "--length --reuse", "--length 0", "--length 1021", "--ram --ram", "--reuse --reuse", "--length 1 --length 2", "--change", "--delta", "--reuse --delta", "--delta --ram --delta"} {
		if _, err := chatOptions(strings.Fields(s)); err == nil {
			t.Fatal(s)
		}
	}
	o, err := chatOptions(nil)
	if o != (devChatOptions{limit: 24}) || err != nil {
		t.Fatal(o, err)
	}
	id := chatSession()
	if v, e := strconv.ParseUint(id, 16, 64); e != nil || v == 0 || len(id) != 16 {
		t.Fatal(id)
	}
	// Old firmware is still usable, but cannot honor --reuse.
	var sent bytes.Buffer
	d := device{&sent, bufio.NewReader(strings.NewReader("Pi-LLM ready sara-dev7 ready 96b9bf49\n" + devTestInfo + "\n"))}
	if e := d.devAskSession(io.Discard, ":1 猫\n", id); e == nil || !strings.Contains(e.Error(), "--reuse") || sent.String() != "!:dev info\n" {
		t.Fatal(e, sent.String())
	}
}

func TestPrefixFrames(t *testing.T) {
	const request = ":~@0123456789abcdef1 猫\n"
	const raw = "pi-llm / sarashina2.2 SFM2\nINPUT 9 500 2 8\nPREFIX 3\nLAYER 4 6\nLAYER 4 12\nLAYER 4 18\nLAYER 4 24\nTOKEN 1 666 3f800000 3 3e800000 3000000\nPIECE 1 666 e78cab\nTEXT 猫\nSTATS tokens=1 eos=0 first_us=3000000 decode_us=0 total_us=3000000 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=1 load_us=123\n[done]\n"
	run := func(frame, reply string) (saraResult, error) {
		d := device{new(bytes.Buffer), bufio.NewReader(strings.NewReader(reply))}
		return d.saraGenerate(frame, io.Discard, false)
	}
	if r, e := run(request, raw); e != nil || r.reused != 3 || r.text != "猫" {
		t.Fatal(e, r)
	}
	for _, bad := range []string{"", "PREFIX 1\n", "PREFIX 3\nPREFIX 0\n", "PREFIX 4\n", "PREFIX -2\n", "PREFIX 2 3\n", "PREFIX no\n"} {
		if _, e := run(request, strings.Replace(raw, "PREFIX 3\n", bad, 1)); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	for _, frame := range []string{":~1 猫\n", ":@0123456789abcdef1 猫\n", ":~@00000000000000001 猫\n", ":~@bad1 猫\n", ":~@+123456789abcdef1 猫\n"} {
		if _, e := run(frame, raw); e == nil {
			t.Fatal("accepted", frame)
		}
	}
	fields := strings.Fields("PROFILE X 1 frames=265 unpack=23 embed=5 cpu=0 prep=50 wait=51 collect=6 gpu_lo=45 gpu_hi=60 overlap_lo=12 overlap_hi=15 calls=265 ahead=264 v3d=300000000")
	for _, k := range []int{-1, 0, 1, 17, 34, 35, 36} {
		_, e := parseSaraProfileAt(fields, "X", 1, 35, k)
		if (e == nil) != (k == 34) {
			t.Fatal(k, e)
		}
	}
}

func (p prefixTrial) clocks(t *testing.T) {
	t.Helper()
	within := func(hz, want uint64) bool { return hz >= want-want/100000 && hz <= want+want/100000 }
	for _, v := range p.profiles {
		if !within(v["v3d"], 300000000) {
			t.Fatal("V3D clock", v["v3d"])
		}
	}
	for _, line := range strings.Split(p.raw, "\n") {
		if !strings.HasPrefix(line, "STATS ") {
			continue
		}
		v, e := saraNumbers(strings.Fields(line)[1:])
		if e != nil || v["flags"] != 0 || v["boost_error"] != 0 || !within(v["run_arm"], 1000000000) || !within(v["end_arm"], 1000000000) || !within(v["idle_arm"], 700000000) {
			t.Fatalf("clock or flags %v %s", e, line)
		}
		return
	}
	t.Fatal("missing clock data")
}

// This integration test never transfers a model or runs a new firmware.
func TestDevPrefixBoard(t *testing.T) {
	if os.Getenv("SARA_DEV_PREFIX_BOARD") != "1" {
		t.Skip("requires a connected, verified X-mode Pi Zero W")
	}
	pairs := [][2]string{
		{"森の小道を歩いていると、古い石の道標がありました。右は湖、左は村と書いてあります。湖に行くのはどちらですか。", "森の小道を歩いていると、古い石の道標がありました。右は湖、左は村と書いてあります。村に行くのはどちらですか。"},
		{"土曜日の午後に家でパンを焼きました。小麦粉、牛乳、砂糖、バターを使いました。翌朝は残りのパンでサンドイッチを作ります。おすすめの具は何ですか。", "土曜日の午後に家でパンを焼きました。小麦粉、牛乳、砂糖、バターを使いました。パンをどう保存しますか。"},
		{"机の上に青い箱と白い箱があります。最初に赤い鉛筆を青い箱に入れ、それから白い箱に移しました。鉛筆はどこですか。", "机の上に青い箱と白い箱があります。最初に赤い鉛筆を青い箱に入れ、それから白い箱に移しました。最初はどちらに入れましたか。"},
	}
	err := withPiPort("", func(rw io.ReadWriter) error {
		d := device{rw, bufio.NewReaderSize(rw, 16384)}
		v, err := d.devWait(os.Stdout)
		if err != nil {
			return err
		}
		if !v.valid || v.phase != "idle" || v.source != "ram" || !v.prefix || v.model != (devID{saraBytes, 0x96b9bf49}) {
			return fmt.Errorf("wrong device %+v", v)
		}
		c, err := d.devCapabilities(v)
		if err != nil {
			return err
		}
		if !c.checked || c.mode != "X" || c.digest != 0xe6d9b407 {
			return fmt.Errorf("wrong mode %+v", c)
		}
		for i, p := range pairs {
			key := "@" + chatSession()
			var results []prefixTrial
			for j, trial := range []struct{ name, key, prompt string }{
				{"base", "", p[0]}, {"prime", key, p[0]}, {"repeat", key, p[0]}, {"edit", key, p[1]}, {"control", "", p[1]},
			} {
				fmt.Printf("TRIAL %d %s %q\n", i+1, trial.name, trial.prompt)
				r := prefixRequest(t, &d, "X", 8, trial.key, trial.prompt)
				fmt.Print(r.raw)
				r.clocks(t)
				expected := 0
				if j == 2 || j == 3 {
					expected = commonInput(results[j-1].inputs, r.inputs)
				}
				if r.reused != expected || (j == 2 || j == 3) && expected < 2 {
					t.Fatal("common length", r.reused, expected)
				}
				fmt.Printf("MEASURE %d %s %d %d %d %d %d %d %d %d\n", i+1, trial.name, len(r.inputs), r.reused, len(r.ids), r.first, r.decode, r.total, r.firstWall, r.wall)
				results = append(results, r)
			}
			results[0].same(t, results[1])
			results[0].same(t, results[2])
			results[3].same(t, results[4])
			fmt.Printf("PASS pair %d inputs, output, both IDs and scores\n", i+1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
