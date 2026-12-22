package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"testing"
)

func TestWM4RecordChecks(t *testing.T) {
	const valid = "pi-llm / ja-wm100\r\n吾輩は猫である。\r\n[stats tokens=16 us=1000000]\r\nwm4 id=1 logits=4294967295\r\nclocks hi=1 lo=0\r\n[done]\r\n"
	r, err := parseWM4(valid, "吾輩", 1)
	if err != nil || r.Micros != 1000000 || r.Fingerprint != "4294967295" || r.Text != "吾輩は猫である。" {
		t.Fatal(r, err)
	}
	for _, bad := range [][2]string{
		{"吾輩", "彼女"}, {"は猫である。", ""}, {"猫", "\xff"}, {"wm100", "wm45"}, {"id=1", "id=2"}, {"tokens=16", "tokens=15"}, {"us=1000000", "us=0"},
		{"4294967295", "4294967296"}, {"clocks", "absent"}, {"[done]\r\n", ""},
	} {
		if _, err := parseWM4(strings.Replace(valid, bad[0], bad[1], 1), "吾輩", 1); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	var rows [5]wm4Reply
	if wm4Match(rows) == nil {
		t.Error("accepted empty trial")
	}
	for i := 1; i < 5; i++ {
		rows[i] = r
	}
	rows[3].Text = "別"
	rows[4].Text = "別"
	if err := wm4Match(rows); err != nil {
		t.Fatal(err)
	}
	rows[4].Fingerprint = "0"
	if wm4Match(rows) == nil {
		t.Fatal("accepted equal text with different logits")
	}
	rows[4] = r
	if wm4Match(rows) == nil {
		t.Fatal("accepted different text with identical fingerprint")
	}
}

func TestWM4FirmwareGuard(t *testing.T) {
	for _, s := range []string{"pixel-w2 stats-v1 len1024 qpu-v1 ram1", "ja-wm100 stats-v1", "ja-wm45 stats-v1 wm4-v1", "ja-wm100 stats-v1 wm4-v10"} {
		var sent bytes.Buffer
		d := &device{ReadWriter: &sent, reader: bufio.NewReader(strings.NewReader("Pi-LLM ready prompt-v2 " + s + "\r\n"))}
		if wm4Bench(d) == nil || sent.String() != "!" {
			t.Fatalf("wrong firmware accepted or sent data to %q", s)
		}
	}
}

func TestWM4OfflineFormat(t *testing.T) {
	blank := wm4Blank()
	for _, b := range [][]byte{nil, blank, blank[1:], append(blank, 1)} {
		if wm4Decode(b, io.Discard) == nil {
			t.Fatal("accepted empty or wrong-sized log")
		}
	}
	var output bytes.Buffer
	le := binary.LittleEndian
	for i, p := range wm4Trials {
		for j, v := range p.order {
			k := i*4 + j
			row := blank[1024*k : 1024*(k+1)]
			copy(row, "WM4DONE1")
			le.PutUint32(row[8:], uint32(k))
			le.PutUint32(row[12:], 300)
			n := copy(row[20:], fmt.Sprintf("pi-llm / ja-wm100\r\n%sテスト\r\n[stats tokens=16 us=210]\r\nwm4 id=%c logits=5\r\nclocks hi=0 lo=1\r\n[done]\r\n", p.prefix, v))
			le.PutUint32(row[16:], uint32(n))
			le.PutUint32(row[1020:], crc32.ChecksumIEEE(row[:1020]))
		}
	}
	if err := wm4Decode(blank, &output); err != nil || strings.Count(output.String(), "\n") != 17 {
		t.Fatal(err, output.String())
	}
	prefix := wm4Blank()
	copy(prefix[:10240], blank[:10240])
	if wm4Decode(prefix, io.Discard) == nil {
		t.Fatal("partial data passed complete verification")
	}
	output.Reset()
	if err := wm4Records(prefix, &output, true); err != nil || strings.Count(output.String(), "\n") != 11 {
		t.Fatal(err, output.String())
	}
	prefix[12020] ^= 1
	if wm4Records(prefix, io.Discard, true) == nil {
		t.Fatal("accepted corruption after blank records")
	}
	blank[len(blank)-1] ^= 1
	output.Reset()
	if wm4Decode(blank, &output) == nil || output.Len() != 0 {
		t.Fatal("corrupt log produced output")
	}
}
