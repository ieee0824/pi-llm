package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestDevPlanOnlyReadsStatus(t *testing.T) {
	k := devTestImage(t, []byte("SFM2\x64test"))
	k.planOnly = true
	for _, version := range []int{1, 6} {
		header := fmt.Sprintf("Pi-LLM ready sara-dev%d ready %08x\nDEV info sd 00000000 %08x %08x 1 idle 00000000 00000000 00000000 00000000\n", version, k.model.crc, k.model.size, k.model.crc)
		want := "!:dev info\n"
		if version == 6 {
			header += "DEV caps H 1 1c000000 sfm2\n"
			want += ":dev caps\n"
		}
		var sent, out bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(header))}
		err := d.devRun(&out, k, "", false)
		if err != nil || sent.String() != want || !strings.Contains(out.String(), "source=ram resume=0 sd=0 usb=0") || !strings.Contains(out.String(), "payload_usb_estimate=128 payload_usb_max=128") {
			t.Fatalf("%v sent=%q out=%q", err, sent.String(), out.String())
		}
	}
}

func TestDevPlanPartialRanges(t *testing.T) {
	k := devImage{id: devID{size: 100}, model: devID{size: 200}, layout: "sfm2"}
	spans := []devSpan{{off: 10, n: 20}, {off: 60, n: 30}}
	for _, tc := range []struct {
		phase           string
		code, weights   uint32
		reset, need, sd bool
		text, totals    string
	}{
		{"idle", 0, 0, true, true, false, "source=sd+usb resume=0 sd=50 usb=150", "estimate=200 payload_usb_max=250"},
		{"kernel", 15, 0, false, false, false, "source=ram resume=0 sd=0 usb=0", "estimate=55 payload_usb_max=85"},
		{"model", 100, 15, false, true, false, "source=sd+usb resume=15 sd=45 usb=140", "estimate=140 payload_usb_max=140"},
		{"model", 100, 95, false, true, false, "source=usb resume=95 sd=0 usb=105", "estimate=105 payload_usb_max=105"},
		{"model", 100, 15, false, true, true, "source=sd resume=0 sd=200 usb=0", "estimate=0 payload_usb_max=0"},
		{"ready", 100, 200, false, true, false, "source=staged resume=200 sd=0 usb=0", "estimate=0 payload_usb_max=0"},
		{"ready", 100, 200, true, true, true, "source=sd resume=0 sd=200 usb=0", "estimate=50 payload_usb_max=100"},
	} {
		var b bytes.Buffer
		err := k.preview(&b, devInfo{phase: tc.phase, k: tc.code, m: tc.weights}, tc.reset, tc.need, tc.sd, spans, spans)
		if err != nil || !strings.Contains(b.String(), tc.text) || !strings.Contains(b.String(), tc.totals) {
			t.Fatalf("%+v: %v %s", tc, err, b.String())
		}
	}
	for _, spans := range [][]devSpan{{{off: 10, n: 0}}, {{off: 80, n: 21}}, {{off: ^uint32(0), n: 1}}, {{off: 90, n: 10}, {off: 92, n: 7}}} {
		if _, err := devPlanReuse(spans, 0, 100, true); err == nil {
			t.Errorf("accepted %v", spans)
		}
	}
	if err := k.preview(io.Discard, devInfo{phase: "model", k: 100, m: 201}, false, true, false, nil, nil); err == nil {
		t.Fatal("accepted excess model bytes")
	}
}

func TestDevIfChangedRestoresOriginalFromSD(t *testing.T) {
	// The original SD receiver only supports USB, the RAM versions can
	// request a local restore. Explicit transfer options must still win.
	k := devTestImage(t, []byte("SFM2\x64same"))
	k.model, k.planOnly = devID{saraBytes, 0x96b9bf49}, true
	for _, tc := range []struct {
		version                  int
		refresh, full, delta, sd bool
	}{
		{8, true, false, false, true},
		{2, true, false, false, true},
		{1, true, false, false, false},
		{8, true, true, false, false},
		{8, true, false, true, false},
		{8, false, false, false, false},
	} {
		k.ifChanged, k.full, k.delta = tc.refresh, tc.full, tc.delta
		header := fmt.Sprintf("Pi-LLM ready sara-dev%d ready c1e2d768\nDEV info ram 12345678 %08x c1e2d768 1 idle 00000000 00000000 00000000 00000000\n", tc.version, 298149068)
		var sent, out bytes.Buffer
		d := device{&sent, bufio.NewReader(strings.NewReader(header))}
		err := d.devRun(&out, k, "", false)
		if sent.String() != "!:dev info\n" {
			t.Fatal("plan changed the receiver", sent.String())
		}
		if tc.sd {
			if err != nil || !strings.Contains(out.String(), "source=sd resume=0 sd=290107570 usb=0") {
				t.Fatal(tc, err, out.String())
			}
		} else if err == nil || !strings.Contains(err.Error(), "supply the matching .sfm") {
			t.Fatal(tc, err, out.String())
		}
	}
}

func TestDevIfChanged(t *testing.T) {
	k := devTestImage(t, []byte("SFM2\x64same"))
	k.ifChanged = true
	reply := func(source, phase string, image uint32, pending devID) string {
		return fmt.Sprintf("Pi-LLM ready sara-dev7 ready %08x\nDEV info %s %08x %08x %08x 1 %s %08x %08x 00000000 00000000\nDEV caps H 1 1c000000 sfm2\n", k.model.crc, source, image, k.model.size, k.model.crc, phase, pending.size, pending.crc)
	}
	idle := reply("ram", "idle", k.id.crc, devID{})
	tests := []struct {
		name, input, model, want string
		plan, fail               bool
	}{
		{"active", idle, "", "RAM unchanged, 0 bytes sent", false, false},
		{"preview", idle, "", "action=keep payload_usb_estimate=0", true, false},
		{"on sd", reply("sd", "idle", k.id.crc, devID{}), "", "usb_estimate=128", true, false},
		{"new code", reply("ram", "idle", k.id.crc^1, devID{}), "", "usb_estimate=128", true, false},
		{"missing local file", idle, t.TempDir() + "/no.sfm", "", false, true},
		{"another update", reply("ram", "kernel", k.id.crc, devID{128, k.id.crc ^ 1}), "", "", false, true},
		{"resume", reply("ram", "kernel", k.id.crc, k.id), "", "resume=true", true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var wire, out bytes.Buffer
			d := device{&wire, bufio.NewReader(strings.NewReader(tc.input))}
			k.planOnly = tc.plan
			err := d.devRun(&out, k, tc.model, false)
			if (err != nil) != tc.fail || !strings.Contains(out.String(), tc.want) || (wire.String() != "!:dev info\n:dev caps\n" && wire.String() != "!:dev info\n") {
				t.Fatalf("err=%v output=%q tx=%q", err, out.String(), wire.String())
			}
		})
	}
	for _, args := range [][]string{{"run", "--if-changed", "--fresh"}, {"plan", "--if-changed", "--fresh"}, {"chat", "--ram", "--length", "0"}} {
		if err := devCommand(args, io.Discard); err == nil || !strings.Contains(err.Error(), "usage:") {
			t.Fatalf("accepted %v: %v", args, err)
		}
	}
}
