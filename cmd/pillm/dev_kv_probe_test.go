package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// QEMU only. The diagnostic image is built in an isolated directory.
// "layer" selects the attention-only test, "sim" adds normal prompts,
// "control" sends the identical prompts to the ordinary K8V7 image.
// "icount" uses guest instruction counts for the layer test only.
// "format" and "format-icount" run the isolated BF16/K8/V7 comparison.
func TestDevKVProbe(t *testing.T) {
	which := os.Getenv("SARA_KV_PROBE")
	if which == "" {
		t.Skip("requires a separate diagnostic build and QEMU")
	}
	format := which == "format" || which == "format-icount"
	if which != "layer" && which != "sim" && which != "control" && which != "icount" && !format {
		t.Fatal("unknown probe mode")
	}
	root(t)
	image := "build/sarashina/y-bottleneck/boot/kernel.img"
	if which == "control" {
		image = devKVKernelPath
	} else if format {
		image = "build/sarashina/y-bottleneck/format/boot/kernel.img"
	}
	k, err := openDevImage(image)
	if err != nil {
		t.Fatal(err)
	}
	model, err := openDevModel(filepath.Join(filepath.Dir(devKVKernelPath), "model.sfm"), k.model)
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
	defer cancel()
	var extra []string
	if which == "icount" || which == "format-icount" {
		extra = []string{"-icount", "shift=4,sleep=off"}
		fmt.Println("ICOUNT shift=4 virtual_ns_per_instruction=16")
	}
	g, err := startDevSim(ctx, "qemu-system-arm", k, model, true, true, os.Stdout, extra...)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	if g.info.window != saraKV2048 || g.caps.mode != "Y" {
		t.Fatal(g.info, g.caps)
	}
	if format {
		checkKVProbe(t, g.device, ":kvformat", "KVFORMAT", 175)
		return
	}
	if which != "control" {
		checkKVProbe(t, g.device, ":kvprobe", "KVPROBE", 162)
		if which == "layer" || which == "icount" {
			return
		}
	}
	session := chatSession()
	ask := func(label, prompt string, count int) saraResult {
		t.Helper()
		fmt.Printf("TRIAL label=%s bytes=%d limit=%d\n", label, len(prompt), count)
		frame := fmt.Sprintf(":~@%sF%d %s\n", session, count, prompt)
		r, e := g.saraGenerateWindow(frame, os.Stdout, true, saraKV2048)
		if e != nil {
			t.Fatal(e)
		}
		if len(r.ids) == 0 || len(r.profiles) != len(r.ids) {
			t.Fatal("incomplete generation")
		}
		for _, p := range r.profiles {
			_, probe := p["kv_qk"]
			if probe != (which != "control") {
				t.Fatal("wrong instrumentation")
			}
			if probe {
				subtotal := p["kv_put"] + p["kv_zero"] + p["kv_poll"] + p["kv_qk"] + p["kv_soft"] + p["kv_pv"]
				if subtotal > p["attention"] || p["proj_head"] == 0 {
					t.Fatal("bad diagnostic timing", p)
				}
			}
		}
		fmt.Printf("SUMMARY input=%d reused=%d outputs=%d wall_us=%d\n", len(r.inputs), r.reused, len(r.ids), r.wall)
		return r
	}
	const capital = "日本の首都はどこですか。"
	const animal = "猫はどんな動物ですか。"
	first := ask("capital", capital, 6)
	if first.text != "日本の首都は東京です。" || first.reused != 0 {
		t.Fatal("capital", first.text, first.reused)
	}
	a := ask("animal", animal, 6)
	if a.reused != 0 {
		t.Fatal("unexpected reuse")
	}
	// The chat marker plus 猫 are also a common prefix of animal and
	// every history prompt. Only reuse within the increasing-length set.
	session = chatSession()
	var prev []int
	for _, copies := range []int{6, 30, 62, 94, 126, 254} {
		r := ask(fmt.Sprintf("cat%d", copies), strings.Repeat("猫。", copies), 4)
		if len(r.inputs) != copies*2+3 || r.reused != commonInput(prev, r.inputs) {
			t.Fatal("length or prefix", copies, len(r.inputs), r.reused)
		}
		prev = r.inputs
	}
	session = chatSession()
	b := ask("animal2", animal, 6)
	last := ask("capital2", capital, 6)
	if b.reused != 0 || last.reused != 0 {
		t.Fatal("unexpected final reuse", b.reused, last.reused)
	}
	if !slices.Equal(a.ids, b.ids) || !slices.Equal(first.ids, last.ids) {
		t.Fatal("generation changed across the context sweep")
	}
}

func checkKVProbe(t *testing.T, d *device, command, label string, count int) {
	t.Helper()
	if _, err := io.WriteString(d, command+"\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := saraReadLine(d.reader); err != nil || !saraBanner(line) {
		t.Fatal(line, err)
	} else {
		fmt.Println(line)
	}
	if command == ":kvprobe" {
		if line, err := saraReadLine(d.reader); err != nil || !strings.HasPrefix(line, "KVCAL pairs=8192 ") {
			t.Fatal(line, err)
		} else {
			fmt.Println(line)
		}
	}
	for i := 0; i <= count; i++ {
		line, err := saraReadLine(d.reader)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println(line)
		if (i == count && line != "[done]") || (i < count && !strings.HasPrefix(line, label+" ")) {
			t.Fatal("unexpected probe response", line)
		}
	}
}
