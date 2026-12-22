package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevSimOptions(t *testing.T) {
	for _, v := range []struct {
		args  string
		n     int
		reuse bool
		q     string
	}{
		{"", 24, false, ""},
		{"--length 16", 16, false, ""},
		{"--reuse --length 2", 2, true, ""},
		{"--length 2 --reuse", 2, true, ""},
		{"猫", 0, false, ":6 猫\n"},
		{"--length 2 犬", 0, false, ":2 犬\n"},
		{"-- --help", 0, false, ":6 --help\n"},
		{"--length 3 -- --ram", 0, false, ":3 --ram\n"},
	} {
		n, cache, q, e := devSimOptions(strings.Fields(v.args))
		if n != v.n || cache != v.reuse || q != v.q || e != nil {
			t.Fatal(v, n, cache, q, e)
		}
	}
	for _, s := range []string{"--keep-open", "--length", "--length 0", "--length 1021 猫", "--reuse --reuse", "--ram", "--ram 犬", "--ram --delta", "--delta", "--reuse 猫", "--port /dev/no", "a b", "--length 1 --unknown", "--unknown", "--length 1 --length 2"} {
		if _, _, _, e := devSimOptions(strings.Fields(s)); e == nil {
			t.Fatal(s)
		}
	}
	if _, _, _, e := devSimOptions([]string{"a\nb"}); e == nil {
		t.Fatal("two lines")
	}
	if e := devCommand([]string{"--port", "disabled", "sim"}, io.Discard); e == nil || !strings.Contains(e.Error(), "usage:") {
		t.Fatal("must never open a serial port", e)
	}
}

func TestDevSimEntry(t *testing.T) {
	// clang -target arm-none-eabi -mcpu=arm1176jzf-s, raw text section.
	const asm = "0c009fe50010e0e108209fe50230e0e102f9a0e331444c5078563412"
	if got := hex.EncodeToString(devSimEntry(0x12345678, false)); got != asm {
		t.Fatal(got)
	}
}

func TestDevSimQEMU(t *testing.T) {
	if os.Getenv("SARA_DEV_SIM_TEST") != "1" {
		t.Skip("requires qemu-system-arm and default dev build")
	}
	root(t)
	const q = "日本の首都はどこですか。\n"
	var out bytes.Buffer
	e := devSim([]string{"--reuse", "--length", "6"}, strings.NewReader(q+"/status\n/plan\n/reload\n"+q+"/quit\n"), &out)
	t.Log(out.String())
	if e != nil || !strings.Contains(out.String(), "model=96b9bf49 layout=q4x16") ||
		strings.Count(out.String(), "入力受付まで ") != 1 || !strings.Contains(out.String(), "plan only action=keep") ||
		!strings.Contains(out.String(), "RAM unchanged, 0 bytes sent") ||
		strings.Count(out.String(), "日本の首都は東京です。") != 2 ||
		strings.Count(out.String(), "冒頭の6トークンを再利用します。") != 1 {
		t.Fatal("QEMU RAM chat", e)
	}
}

// Each Read begins after the scanner consumed the previous input. Replace
// the build only between commands, as a developer would in another shell.
type simSteps []func() string

func (steps *simSteps) Read(p []byte) (int, error) {
	if len(*steps) == 0 {
		return 0, io.EOF
	}
	step := (*steps)[0]
	*steps = (*steps)[1:]
	s := step()
	if len(p) < len(s) {
		return 0, io.ErrShortBuffer
	}
	return copy(p, s), nil
}

func TestDevSimReloadQEMU(t *testing.T) {
	mode := os.Getenv("SARA_DEV_SIM_RELOAD")
	if mode != "1" && mode != "packed" {
		t.Skip("QEMU build pair and alternate archive required")
	}
	root(t)
	abs := func(path string) string {
		t.Helper()
		if path == "" {
			t.Fatal("missing fixture path")
		}
		v, e := filepath.Abs(path)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	mix := abs("build/sarashina/zero/mix")
	config := abs("build/sarashina/0.5b/config.json")
	initial := abs(os.Getenv("SARA_DEV_SIM_PREVIOUS"))
	current := abs(devKernelPath)
	original := abs(filepath.Join(filepath.Dir(devKernelPath), "model.sfm"))
	alternate := abs(os.Getenv("SARA_DEV_SIM_ALTERNATE"))
	second := abs(os.Getenv("SARA_DEV_SIM_MODEL"))
	assets := abs(filepath.Join(filepath.Dir(devKernelPath), "..", "assets"))
	var kernels []devImage
	for _, path := range []string{initial, current, alternate} {
		k, err := openDevImage(path)
		if err != nil {
			t.Fatal(err)
		}
		kernels = append(kernels, k)
	}
	if kernels[0].id == kernels[1].id || kernels[0].model != kernels[1].model ||
		kernels[1].model == kernels[2].model || kernels[0].layout != kernels[1].layout {
		t.Fatal("need a code-only change followed by a different model")
	}
	t.Chdir(t.TempDir())
	boot := filepath.Dir(devKernelPath)
	if err := os.MkdirAll(boot, 0700); err != nil {
		t.Fatal(err)
	}
	link := func(from, to string) {
		t.Helper()
		if e := os.Symlink(from, to+".next"); e != nil {
			t.Fatal(e)
		}
		if e := os.Rename(to+".next", to); e != nil {
			t.Fatal(e)
		}
	}
	args := []string{"--length", "6", "--reuse"}
	if mode == "packed" {
		args = append(args, "--prepack")
		for to, from := range map[string]string{"build/sarashina/zero/mix": mix, "build/sarashina/0.5b/config.json": config} {
			if e := os.MkdirAll(filepath.Dir(to), 0700); e != nil {
				t.Fatal(e)
			}
			link(from, to)
		}
	}
	link(assets, filepath.Join(boot, "..", "assets"))
	link(initial, devKernelPath)
	link(original, filepath.Join(boot, "model.sfm"))
	const q = "日本の首都はどこですか。\n"
	steps := simSteps{
		func() string { return "/status\n/plan\n" + q },
		func() string { link(current, devKernelPath); return "/plan\n/reload\n/status\n" + q },
		func() string { link(alternate, devKernelPath); return "/reload\n/status\n" + q }, // mismatched build
	}
	boots, hits := 3, 1
	if mode == "packed" {
		// A valid model with a failed host-side preparer must not
		// displace the guest or clear the prefix of the last prompt.
		steps = append(steps, func() string {
			link(second, filepath.Join(boot, "model.sfm"))
			link(mix+".missing", "build/sarashina/zero/mix")
			return "/reload\n/status\n" + q
		})
		boots++
		hits++
	}
	steps = append(steps,
		func() string {
			if mode == "packed" {
				link(mix, "build/sarashina/zero/mix")
			}
			link(second, filepath.Join(boot, "model.sfm"))
			return "/plan\n/reload\n/status\n" + q
		},
		func() string {
			link(current, devKernelPath)
			link(original, filepath.Join(boot, "model.sfm"))
			return "/reload\n/status\n" + q + "/quit\n"
		},
	)
	var out bytes.Buffer
	err := devSim(args, &steps, &out)
	t.Log(out.String())
	if err != nil || len(steps) != 0 {
		t.Fatal("simulation", err, len(steps))
	}
	if mode == "packed" && (strings.Count(out.String(), "Macで配置済み  ARMで照合完了") != 3 ||
		strings.Count(out.String(), "起動に失敗したため、元のQEMUで続けます。") != 1) {
		t.Fatal("bad recovery or verification of host-packed banks")
	}
	for key, n := range map[string]int{
		"日本の首都は東京です。":                   boots + 2,
		"QEMUでRAM起動と重みを検査中":             boots,
		"ビルドを確認できないため":                  1,
		"plan only action=restart-qemu": 1,
		"plan only action=keep":         1,
		"入力受付まで ":                       1,
		"モデルの切り替えに ":                    2,
		"model reused, 0 bytes sent":    1,
		"QEMU ready  image=":            4,
		"冒頭の6トークンを再利用します。":              hits,
	} {
		if strings.Count(out.String(), key) != n {
			t.Fatalf("%q expected %d", key, n)
		}
	}
	for i, k := range kernels {
		want := fmt.Sprintf("QEMU ready  image=%08x model=%08x", k.id.crc, k.model.crc)
		if strings.Count(out.String(), want) != []int{1, 2, 1}[i] {
			t.Fatal(want)
		}
	}
}
