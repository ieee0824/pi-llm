package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPairBeforeTakingMedian(t *testing.T) {
	// The ratio of the two medians would be 10/9.
	b := block{data: map[int64][]row{
		0: {{"us": 8}, {"us": 10}, {"us": 18}},
		1: {{"us": 4}, {"us": 10}, {"us": 9}},
	}}
	r := b.paired(1, "us")
	if median(r) != 2 || !slices.Equal(r, []float64{2, 1, 2}) || median([]float64{4, 1, 3, 2}) != 2.5 {
		t.Fatal(r)
	}
}

func TestWholeModelReplay(t *testing.T) {
	before, a := sequence("control.log")
	after, b := sequence("candidate.log")
	if before == after || len(a) != len(b) {
		t.Fatal("missing separate image")
	}
	predictions := 0
	for i, q := range a {
		predictions += len(q.steps)
		if q.skew > .01 || b[i].skew > .01 || q.reused != b[i].reused || !samePredictions(q, b[i]) {
			t.Fatal(q.tag)
		}
	}
	if predictions != 70 {
		t.Fatal(predictions)
	}
	_, p := paired("pair-host-smoke.log", true)
	if p[0].a.cpuS <= 0 || p[0].b.cpuS <= 0 {
		t.Fatal("missing process clock")
	}
	rejected(t, func() { paired(withChange(t, "pair-host-smoke.log", "PROCESS warmA ", "IGNORED warmA "), true) })
	_, p = paired("board-pair.log", false)
	if len(p) != 6 || !p[0].b.board || len(p[0].a.steps) != 8 {
		t.Fatal("invalid long-context test")
	}
}

func TestArmVariants(t *testing.T) {
	for i, v := range []string{"d7", "d8", "d9", "d10", "d11", "d12"} {
		name := []string{"vector", "tag", "ablation", "d10", "d11", "d12"}[i]
		checkPlatforms(name+".log", "board-"+v+".log")
		readLayer("board-" + v + "-smoke.log")
		if i >= 3 {
			checkPlatforms(v+"-smoke.log", "board-"+v+"-smoke.log")
		}
	}
	checkPlatforms("d13-check.log", "board-d13-check.log")
	checkPlatforms("d13-check2.log", "board-d13-restart-check.log")
	checkPlatforms("d13-stages.log", "board-d13-stages.log")
	rejected(t, func() { checkPlatforms("d13-check.log", "board-check.log") })
	for _, name := range []string{"board-d13-check.log", "board-d13-restart-check.log"} {
		for _, g := range readLayer(name).groups {
			if g.end != 2047 || g.kind != "KVFAST" {
				continue
			}
			for _, r := range g.paired(1, "us") {
				if 1-1/r < 0.05 {
					t.Fatalf("confirmation criteria failed: %s %v", name, r)
				}
			}
		}
	}
}

func TestTripleSmoke(t *testing.T) {
	f, a, _ := readTriples("triple-smoke.log", true)
	y, b, _ := readTriples("board-triple-smoke.log", true)
	if f != y || len(a) != 1 || len(b) != 1 || a[0].runs[2].board || !b[0].runs[2].board || a[0].runs[0].inputIds != b[0].runs[0].inputIds {
		t.Fatal("wrong set of engines or inputs")
	}
	for _, change := range [][2]string{
		{"KVROUTE C", "KVROUTE B"},
		{"TRIPLE 1 ABC", "TRIPLE 1 BAC"},
		{"tag=warmB", "tag=warmC"},
		{"tag=triple1A", "tag=triple2A"},
		{"PREFIX 7", "PREFIX 6"},
		{"text=\"海は\"", "text=\"違う\""},
	} {
		name := withChange(t, "board-triple-smoke.log", change[0], change[1])
		rejected(t, func() { readTriples(name, true) })
	}
}

func TestDeployedChat(t *testing.T) {
	for _, sample := range []struct{ path, image, device string }{
		{"cli-current.log", "d107fc38", "（CPU）"},
		{"board-chat.log", "251c0b76", "（CPU+GPU Y）"},
	} {
		data, err := os.ReadFile(sample.path)
		if err != nil {
			t.Fatal(err)
		}
		log := string(data)
		for _, want := range []string{"image_crc=" + sample.image, "model_crc=96b9bf49", "context=2048 kv=K8V7",
			"action=keep payload_usb_estimate=0", "RAM unchanged, 0 bytes sent", "冒頭の6トークンを再利用します。"} {
			if !strings.Contains(log, want) {
				t.Errorf("%s missing %s", sample.path, want)
			}
		}
		if strings.Count(log, "日本の首都は東京です。") != 2 || strings.Count(log, sample.device) != 2 {
			t.Fatalf("unexpected response or device in %s", sample.path)
		}
	}
}

func TestPiTriples(t *testing.T) {
	image, rounds, setup := readTriples("board-triple.log", false)
	if image != "e8bb2d12" || len(setup) != 4 || len(rounds) != 6 {
		t.Fatal("incomplete three-way comparison", image)
	}
	for _, run := range rounds {
		for _, q := range run.runs {
			if !q.board || !samePredictions(q, setup[3]) || q.reused != 2039 {
				t.Fatal(q.tag)
			}
		}
	}
	for _, change := range [][2]string{
		{"TRIPLE 6 BAC", "TRIPLE 6 ABC"},
		{"tag=triple4C", "tag=triple4A"},
		{"PREFIX 2039", "PREFIX 2038"},
	} {
		path := withChange(t, "board-triple.log", change[0], change[1])
		rejected(t, func() { readTriples(path, false) })
	}
}

func TestSameImageStability(t *testing.T) {
	image, pairs := paired("pair.log", false)
	if image != "b9202fba" || len(pairs) != 6 {
		t.Fatal("incomplete QEMU comparison", image)
	}
	for _, p := range pairs {
		if p.a.board || p.b.board || p.a.cpuS <= 0 || p.b.cpuS <= 0 {
			t.Fatal("missing QEMU process clock", p.a.tag)
		}
	}
	stability("pair.log", "board-pair.log", true)
	rejected(t, func() { stability("pair.log", "pair.log", true) })
	rejected(t, func() { paired(withChange(t, "pair.log", "PROCESS warmB ", "MISSING warmB "), false) })
}

func TestPiImageUnderEmulation(t *testing.T) {
	_, base := sequence("control.log")
	image, measurements := sequence("pi-kernel.log")
	if image != "251c0b76" || len(measurements) != len(base) {
		t.Fatal("wrong firmware or plan", image)
	}
	for i, q := range measurements {
		if q.board || q.reused != base[i].reused || !samePredictions(q, base[i]) {
			t.Fatal(q.tag)
		}
	}
}

func TestRelativeSpread(t *testing.T) {
	m, mad, span := relativeSpread([]float64{99, 98, 100, 102, 102, 100})
	if m != 100 || mad != 1.5 || span != 4 {
		t.Fatal(m, mad, span)
	}
	rejected(t, func() { relativeSpread([]float64{1, 0}) })
	stability("check.log", "board-check.log", false)
	rejected(t, func() { stability("board-check.log", "check.log", false) })
	rejected(t, func() { stability("check.log", "board-stages.log", false) })
}

func TestHostClock(t *testing.T) {
	for sample, want := range map[string]float64{"10:01.25": 601.25, "62:05.20": 3725.20, "1:02:05.20": 3725.20} {
		if v := cpuSeconds(sample); v != want {
			t.Fatal(sample, v)
		}
	}
	for _, s := range []string{"-1:03.01", "2:75.4", "1:00:NaN", ""} {
		rejected(t, func() { cpuSeconds(s) })
	}
}

func TestBoardLayer(t *testing.T) {
	control := readLayer("check.log")
	for _, file := range []string{"board-check.log", "board-stages.log"} {
		b := readLayer(file)
		if !b.board || b.virtual || b.image != control.image {
			t.Fatal(file)
		}
		for _, g := range b.groups[2:] {
			if !slices.ContainsFunc(control.groups, func(v *block) bool { return v.n == g.n && v.end == g.end && v.crc == g.crc }) {
				t.Fatalf("QEMU vs Pi result at %d rows, %d queries", g.end, g.n)
			}
		}
	}
	rejected(t, func() { combine([]string{"board-check.log", "check.log"}) })
}

const oldPiLog = "../2026-12-24-sarashina-kv2048-ram/pi.log"

func TestOriginalWindow(t *testing.T) {
	id, _, a := readWindow(oldPiLog)
	if id != "c626818d" || len(a) != 5 || a[1]["first_us"] != 2749576037 {
		t.Fatal("incorrect original window")
	}
	for _, change := range [][2]string{
		{"ERROR context", "ERROR invalid"},
		{"reused=2046", "reused=2045"},
		{"mode=Y gpu_checked=true", "mode=Y gpu_checked=false"},
		{"run_arm=1000000000", "run_arm=700000000"},
		{"calls=30745", "calls=30744"},
	} {
		file := withChange(t, oldPiLog, change[0], change[1])
		rejected(t, func() { readWindow(file) })
	}
	rejected(t, func() { reportWindow(oldPiLog, oldPiLog) })
}

func TestShippingWindow(t *testing.T) {
	reportWindow(oldPiLog, "board-window.log")
	id, _, _ := readWindow("board-window.log")
	if id != "251c0b76" {
		t.Fatal("wrong deployment image")
	}
	for _, change := range [][2]string{
		{"PREFIX 2046", "PREFIX 2045"},
		{"INPUT 9 1791", "INPUT 9 1792"},
		{"日本の首都は東京です。", "別の文章"},
	} {
		file := withChange(t, "board-window.log", change[0], change[1])
		rejected(t, func() { reportWindow(oldPiLog, file) })
	}
}

func TestBoardTiming(t *testing.T) {
	img, p := paired("board-pair-smoke.log", true)
	f, q := paired("pair-smoke.log", true)
	if len(p) != 1 || len(q) != 1 || !p[0].a.board || q[0].b.board || img != f {
		t.Fatal(img, f)
	}
	for _, change := range [][2]string{
		{"mode=Y crc=e6d9b407", "mode=Y crc=00000000"},
		{"boost_error=0", "boost_error=1"},
		{"flags=0", "flags=1"},
		{"end_arm=999998000", "end_arm=700000000"},
		{"v3d=300000000", "v3d=250000000"},
		{"PROFILE Y", "PROFILE F"},
		{"calls=265", "calls=0"},
		{"KVROUTE A", "KVROUTE B"},
	} {
		path := withChange(t, "board-pair-smoke.log", change[0], change[1])
		rejected(t, func() { paired(path, true) })
	}
}

func TestAdjacentDifferences(t *testing.T) {
	q := func(tag string, n int64) query { return query{tag: tag, steps: []step{{elapsed: 300}, {elapsed: n}}} }
	gaps := adjacentDifferences([]pair{
		{"AB", q("pair1.0A", 99), q("pair1.0B", 2)},
		{"BA", q("pair2.0A", 6), q("pair2.0B", 6)},
		{"AB", q("pair3.0A", 6), q("pair3.0B", 4)},
		{"BA", q("pair4.1A", 7), q("pair4.1B", 4)},
	})
	if len(gaps) != 2 || gaps[0] < 99.99999 || gaps[0] > 100.00001 || gaps[1] != 0 {
		t.Fatal(gaps)
	}
}

func TestRejectedQueriesAndProfileChecks(t *testing.T) {
	// The deliberate context rejection occurs just once, between
	// the two short prompts and the prefix extension.
	_, queries := sequence("control.log")
	if len(queries) != 12 || queries[6].n != 2047 || queries[7].reused != 2046 || queries[9].reused != 2039 {
		t.Fatal("prefix or request changed")
	}
	for _, change := range [][2]string{
		{"ERROR context", "ERROR token"},
		{"PREFIX 125", "PREFIX 124"},
		{"PROFILE F 1 frames=265", "PROFILE Y 1 frames=265"},
		{"calls=0", "calls=1"},
		{"[done]", ""},
		{"TOKEN 1 3275 41755ef1 33166 415dfd86", "TOKEN 1 3275 41755ef1 33166 415dfd87"},
	} {
		path := withChange(t, "control.log", change[0], change[1])
		rejected(t, func() { sequence(path) })
	}
}

func TestLayerReplay(t *testing.T) {
	for _, name := range []string{"smoke", "dev", "dev-icount", "reuse", "vmla", "burst", "burst-icount", "fuse", "fresh", "fresh2", "fresh-icount", "vector-smoke", "vector", "vector2", "vector-icount", "tag", "tag2", "tag-icount", "ablation", "ablation2"} {
		t.Run(name, func(t *testing.T) {
			a := readLayer(name + ".log")
			if a.virtual != strings.HasSuffix(name, "-icount") {
				t.Fatal("clock")
			}
		})
	}
}

func rejected(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("corrupt sample was accepted")
		}
	}()
	f()
}

func withChange(t *testing.T, src, old, sub string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), old) {
		t.Fatal("test marker not found", old)
	}
	name := filepath.Join(t.TempDir(), "modified.log")
	if err := os.WriteFile(name, []byte(strings.Replace(string(data), old, sub, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestRejectBadLayerData(t *testing.T) {
	for _, change := range [][2]string{
		{"crc=e6d9b407", "crc=00000000"},
		{"model=96b9bf49", "model=f0000000"},
		{"[done]", ""},
		{"\nPASS\n", "\n"},
		{"rep=0 mode=0", "rep=0 mode=1"},
		{"rep=1 mode=1", "rep=2 mode=1"},
		{"n=16 rep=0", "n=8 rep=0"},
		{"rep=0 case=0", "rep=0 case=1"},
		{"timed=1", "timed=0"},
		{"pv=", "x="},
		{" crc=", " crc=0 ignore="},
	} {
		path := withChange(t, "dev.log", change[0], change[1])
		rejected(t, func() { readLayer(path) })
	}
}

func TestScoresArePartOfEquality(t *testing.T) {
	first := query{inputIds: "1 9", text: "空", steps: []step{{20, 10, "4 41000000 5 3f800001"}}}
	second := query{inputIds: "1 9", text: "空", steps: []step{{12, 6, "4 41000000 5 3f800001"}}}
	if !samePredictions(first, second) {
		t.Fatal("clock affected equality")
	}
	second.steps[0].prediction = "4 41000000 5 3f800000"
	if samePredictions(first, second) {
		t.Fatal("changed runner-up score went unnoticed")
	}
}

func TestLockedBenchmark(t *testing.T) {
	checkRun := readLayer("check.log")
	if len(checkRun.groups) != 14 || checkRun.virtual || checkRun.pad != 0 {
		t.Fatal(checkRun.sweep)
	}
	for _, name := range []string{"check2", "check3", "check-icount", "stages", "stages2", "stages3"} {
		trial := readLayer(name + ".log")
		if trial.image != checkRun.image || trial.virtual != strings.HasSuffix(name, "-icount") {
			t.Fatal(name)
		}
		for _, g := range trial.groups[2:] {
			match := slices.ContainsFunc(checkRun.groups, func(o *block) bool { return g.n == o.n && g.end == o.end && g.crc == o.crc })
			if !match {
				t.Fatalf("%s disagrees at %d × %d", name, g.end, g.n)
			}
		}
	}
	for _, change := range [][2]string{
		{"rep=0 case=1", "rep=0 case=2"},
		{"timed=0 us=", "timed=1 us="},
		{"end=1025 n=1", "end=1024 n=1"},
	} {
		path := withChange(t, "check.log", change[0], change[1])
		rejected(t, func() { readLayer(path) })
	}
}
