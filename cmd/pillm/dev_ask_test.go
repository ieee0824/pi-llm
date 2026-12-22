package main

import (
	"bufio"
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestDevAskOptions(t *testing.T) {
	for _, args := range [][]string{
		nil, {""}, {"--length"}, {"--length", "0", "猫"}, {"--length", "1021", "猫"}, {"--length", "1", "猫\n:dev info"}, {"猫", "猫"},
		{"--ram"}, {"--ram", ""}, {"--ram", "--ram", "猫"}, {"--length", "6", "--ram", "--length", "6", "猫"},
		{"--ram", "--length", "8", "猫\n:dev info"}, {"--ram", "--unknown"}, {"--ram", "--"}, {"--ram", "--reuse", "猫"},
	} {
		if _, ram, e := devAskOptions(args); e == nil || ram {
			t.Fatalf("accepted %q", args)
		}
	}
	for _, tc := range []struct {
		args []string
		want string
		ram  bool
	}{
		{[]string{"猫"}, ":6 猫\n", false},
		{[]string{"--length", "8", "海の色"}, ":8 海の色\n", false},
		{[]string{"--ram", "--length", "8", "海の色"}, ":8 海の色\n", true},
		{[]string{"--length", "8", "--ram", "海の色"}, ":8 海の色\n", true},
		{[]string{"--ram", "猫"}, ":6 猫\n", true},
		{[]string{"--", "--ram"}, ":6 --ram\n", false},
	} {
		if s, ram, e := devAskOptions(tc.args); e != nil || ram != tc.ram || s != tc.want {
			t.Fatal(tc.args, s, ram, e)
		}
	}
}

func TestDevCaps(t *testing.T) {
	const good = "DEV caps H 1 1c000000 sfm2"
	c, err := parseDevCaps(good)
	if err != nil || c.armBytes != 448<<20 || !c.checked || c.mode != "H" {
		t.Fatal(c, err)
	}
	for _, line := range []string{"", good + " extra", "DEV caps X 1 1c000000 sfm2", "DEV caps H 2 1c000000 sfm2", "DEV caps H 1 1c0 sfm2", "DEV caps H 1 1c000001 sfm2", "DEV caps G 1 ffffffff sfm2", "DEV caps H 0 17f00000 sfm2", "DEV caps H 1 1c000000 raw"} {
		if _, e := parseDevCaps(line); e == nil {
			t.Fatalf("accepted %q", line)
		}
	}
}

const devTestCatResponse = "pi-llm / sarashina2.2 SFM2\n" + "INPUT 9 500 2 8\nLAYER 4 6\nLAYER 4 12\nLAYER 4 18\nLAYER 4 24\nPROFILE %s 1 frames=265 unpack=2000000 embed=30000 cpu=0 prep=20000 wait=6000 collect=5000 gpu_lo=900000 gpu_hi=905000 overlap_lo=894000 overlap_hi=899000 calls=265 ahead=264 v3d=250000000\nTOKEN 1 666 3f800000 3 3e800000 2111111\nTEXT 猫\nSTATS tokens=1 eos=0 first_us=2111111 decode_us=0 total_us=2111111 run_arm=1000000000 end_arm=1000000000 idle_arm=700000000 boost_error=0 flags=0 sd_mode=1 load_us=123\n[done]\n"

func TestDevAsk(t *testing.T) {
	const header = "pi-llm / sarashina2.2 SFM2\n"
	const pass = header + "CHECK frame=30 n=3 m=384 k=1280 g=32 gpu_us=20000\nPASS cases=1 values=1152 max_norm_e9=21 v3d=250000000\n[done]\n"
	const response = devTestCatResponse
	const on = "DEV caps H 1 1c000000 sfm2\n"
	const off = "DEV caps H 0 1c000000 sfm2\n"
	for i, tc := range []struct{ version, reply, command, mode string }{
		{"1", pass, ":T\n", "E"},
		{"2", pass, ":T\n", "E"},
		{"3", on, ":dev caps\n", "H"},
		{"3", off + pass + on, ":dev caps\n:T\n:dev caps\n", "H"},
		{"3", off + pass + off, ":dev caps\n:T\n:dev caps\n", ""},
		{"3", off + header + "ERROR qpu-init\n[done]\n", ":dev caps\n:T\n", ""},
		{"3", off + pass + strings.Replace(on, " H ", " G ", 1), ":dev caps\n:T\n:dev caps\n", ""},
	} {
		var w, output bytes.Buffer
		reply := "Pi-LLM ready sara-dev" + tc.version + " ready 96b9bf49\n" + devTestInfo + "\n" + tc.reply
		want := "!:dev info\n" + tc.command
		if tc.mode != "" {
			want += ":" + tc.mode + "1 猫\n"
			reply += fmt.Sprintf(response, tc.mode)
		}
		d := device{&w, bufio.NewReader(strings.NewReader(reply))}
		e := d.devAsk(&output, ":1 猫\n")
		if (e == nil) != (tc.mode != "") || w.String() != want || e == nil && (!strings.Contains(output.String(), "CPU+GPU "+tc.mode) || !strings.Contains(output.String(), "猫\nfirst")) {
			t.Fatalf("case %d, %q %q %v", i, w.String(), output.String(), e)
		}
	}
}

func TestDevPackedCaps(t *testing.T) {
	const good = "DEV caps I 0 1c000000 q4 19200000 3456000 310378304 59807104 f68d9245"
	c, err := parseDevCaps(good)
	if err != nil || c.layout != "q4" || c.mode != "I" || c.high != 59807104 || c.digest != 0xf68d9245 || c.packUS != 19200000 || c.verifyUS != 3456000 {
		t.Fatal(c, err)
	}
	for _, pair := range [][2]string{
		{"I ", "H "}, {"1c000000", "18000000"}, {"q4", "sfm2"}, {"19200000", "-1"}, {"3456000", "0"},
		{"310378304", "310378560"}, {"310378304", "310378306"}, {"59807104", "63000000"}, {"f68d9245", "f68d924"},
	} {
		if _, e := parseDevCaps(strings.Replace(good, pair[0], pair[1], 1)); e == nil {
			t.Fatalf("invalid layout %v", pair)
		}
	}
}

func TestScaleBitsCapabilities(t *testing.T) {
	const line = "DEV caps P 1 1c000000 q4bits 31000000 3500000 310371584 62142464 7072c0e8"
	c, err := parseDevCaps(line)
	if err != nil || c.layout != "q4bits" || c.digest != 0x7072c0e8 || c.mode != "P" {
		t.Fatal(c, err)
	}
	for _, name := range []string{"J", "M", "I", "H", "R", "XY"} {
		if _, err = parseDevCaps(strings.Replace(line, " P ", " "+name+" ", 1)); err == nil {
			t.Fatal(name)
		}
	}
}
