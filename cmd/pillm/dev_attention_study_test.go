package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// This study has no device transport. All firmware and model reads are local.
func TestAttentionStudyQEMU(t *testing.T) {
	mode := os.Getenv("SARA_ATTENTION_STUDY")
	if mode == "" {
		t.Skip("requires QEMU and a prebuilt attention study image")
	}
	root(t)
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Hour)
	defer cancel()
	var args []string
	if m, ok := strings.CutSuffix(mode, "-icount"); ok {
		args = []string{"-icount", "shift=4,sleep=off"}
		fmt.Println("ICOUNT virtual_ns_per_instruction=16")
		mode = m
	}
	kind := os.Getenv("SARA_ATTENTION_IMAGE")
	if kind == "" || strings.Trim(kind, "abcdefghijklmnopqrstuvwxyz-0123456789") != "" {
		t.Fatal("invalid image")
	}
	path := "build/sarashina/attention-next/" + kind + "/boot/kernel.img"
	if mode == "short-live" || mode == "full-live" {
		if kind == "prior" {
			path = "build/sarashina/attention-next/base/run/kernel.img"
		} else if kind != "run" {
			t.Fatal("select the shipping simulator image with SARA_ATTENTION_IMAGE=run")
		} else {
			path = devKVFastSimKernelPath
		}
	}
	k, err := openDevImage(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(devKVKernelPath)
	k.assets = filepath.Join(dir, "..", "assets")
	model, err := openDevModel(filepath.Join(dir, "model.sfm"), k.model)
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	if k.layout != "q4x16" || k.model != (devID{saraBytes, 0x96b9bf49}) {
		t.Fatal("unexpected test image")
	}
	fmt.Printf("STUDY kind=%s image=%08x mode=%s\n", kind, k.id.crc, mode)
	g, err := startDevSim(ctx, "qemu-system-arm", k, model, true, true, os.Stdout, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	if g.info.window != saraKV2048 || g.caps.mode != "Y" || g.caps.digest != 0xe6d9b407 {
		t.Fatal(g.info, g.caps)
	}
	readStudy(t, g.device, mode, "F")
}

func TestAttentionStudyBoard(t *testing.T) {
	mode := os.Getenv("SARA_ATTENTION_BOARD")
	if mode == "" {
		t.Skip("requires a verified RAM image on Pi Zero W")
	}
	kind := os.Getenv("SARA_ATTENTION_IMAGE")
	if kind == "" || strings.Trim(kind, "abcdefghijklmnopqrstuvwxyz-0123456789") != "" {
		t.Fatal("invalid image")
	}
	path := "build/sarashina/attention-next/" + kind + "/boot/kernel.img"
	if mode == "short-live" || mode == "full-live" {
		if kind != "pi" {
			t.Fatal("select the shipping board image with SARA_ATTENTION_IMAGE=pi")
		}
		path = devKVFastPiKernelPath
	}
	withCheckedKVBoard(t, path, func(d *device) {
		fmt.Printf("STUDY kind=%s mode=%s board=true\n", kind, mode)
		readStudy(t, d, mode, "Y")
	})
}

// Replay the prompt in the previous 64-token station story. Keep the
// first and second scores and token boundaries that chat doesn't print.
// No selector, model upload, firmware change or persistent writes.
func TestStationStoryBoard(t *testing.T) {
	if os.Getenv("SARA_STATION_BOARD") != "1" {
		t.Skip("requires the matching fast Pi image in RAM")
	}
	const story = "春の朝、海辺の小さな駅に一匹の猫がやってきました。"
	withCheckedKVBoard(t, devKVFastPiKernelPath, func(d *device) {
		fmt.Printf("STATION Y limit=128 %q\n", story)
		frame := fmt.Sprintf(":~@%sY128 %s\n", chatSession(), story)
		r, err := d.saraGenerateWindow(frame, os.Stdout, true, saraKV2048)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.inputs) != 15 || r.reused != 0 || len(r.ids) != len(r.profiles) || len(r.ids) == 0 ||
			r.flags&15 != 0 || r.boostError != 0 {
			t.Fatal("unexpected station story run")
		}
		for _, p := range r.profiles {
			if p["cpu"] != 0 || p["calls"] != 265 || p["gate_jobs"] != 24 {
				t.Fatal("unexpected projection or activation path")
			}
		}
	})
}

func readStudy(t *testing.T, d *device, mode, engine string) {
	t.Helper()
	switch mode {
	case "input-check":
		if engine != "Y" || os.Getenv("SARA_ATTENTION_IMAGE") != "input" {
			t.Fatal("requires the input study on the Pi")
		}
		testKVFastSequence(t, d, mode, engine, nil)
	case "gate-dev", "gate-ABEF", "gate-ACEF", "gate-ADEF", "gate-ABEG", "gate-ACEG", "gate-ADEG":
		if engine != "Y" || os.Getenv("SARA_ATTENTION_IMAGE") != "gate" {
			t.Fatal("requires the gate study on the Pi")
		}
		testKVFastSequence(t, d, mode, engine, nil)
	case "full", "full-smoke", "full-live", "short-check", "short-live":
		testKVFastSequence(t, d, mode, engine, nil)
	case "dev", "confirm", "breakdown", "smoke", "p-smoke", "p-dev", "p-check":
		if _, err := io.WriteString(d, ":kvfast "+mode+"\n"); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 10000; i++ {
			line, e := saraReadLine(d.reader)
			if e != nil {
				t.Fatal(e)
			}
			fmt.Println(line)
			if i == 0 && saraBanner(line) {
				continue
			}
			if i > 1 && line == "[done]" {
				if s := os.Getenv("SARA_ATTENTION_ROWS"); s != "" && strconv.Itoa(i-1) != s {
					t.Fatal("expected", s, "measurements")
				}
				return
			}
			prefix := "KVFAST "
			if strings.HasPrefix(mode, "p-") {
				prefix = "Q4CPU "
			}
			if !strings.HasPrefix(line, prefix) {
				t.Fatal("invalid or incomplete measurement", line)
			}
		}
		t.Fatal("missing terminator")
	default:
		t.Fatal("unexpected mode")
	}
}

// The full-model checks here always use a fresh session. On a live
// release image, no selector is sent and answers are checked offline
// against the short-check reference. Diagnostic images use reverse
// order on the second pass to separate sequence effects.
func runIndependentStudy(t *testing.T, d *device, mode string,
	ask func(string, string, int, int) prefixTrial, reset func()) {
	t.Helper()
	type question struct {
		n      int
		prompt string
	}
	var prompts []question
	prefix, routes, rounds := "q", "AB", 2
	switch mode {
	case "short-live", "short-check":
		prompts = []question{
			{8, "鹿は何を食べますか。"},
			{10, "What is a compass used for?"},
			{20, "森で見つけた小さな地図に、赤い丸が三つありました。続きの話を書いてください。"},
			{17, "On a cold morning, what happens to the mist over a lake?"},
		}
		if mode == "short-live" {
			routes, rounds = "L", 1
		}
	case "input-check":
		prefix, routes = "i", "ABCD"
		prompts = []question{
			{9, "蜜蜂はどこに住みますか。"},
			{18, "How can I keep fresh mint leaves in the kitchen for a few days?"},
			{25, "春の終わりに植えたヒマワリが、夏休みの初日に花を咲かせた。学校の花壇を見た子供が書いた短い日記を考えてください。"},
			{56, "古い港の桟橋に、一艘の青い船が停まっていた。岸辺では白い犬が一匹、海を見ている。遠くで汽笛が二回鳴ると、犬は起き上がって走り出した。犬はどこに向かったのだろう。続きを想像して書いてください。"},
		}
	default:
		prefix, routes = "g", strings.TrimPrefix(mode, "gate-")
		prompts = []question{
			{12, "鉄道の駅では切符をどこで買いますか。"},
			{28, "晴れた日の海辺で、大きなカモメが一羽、船の真上を飛んでいました。船の上から見える景色を想像して書いてください。"},
			{7, "小石の色は？"},
			{13, "Who looks after the books in a public library?"},
			{21, "古い木の箱から、青いガラスの玉が一つ出てきた。その玉は誰のものだったと思いますか。"},
			{52, "高い山のふもとに、小さな村がありました。村の真ん中には大きな井戸があり、村人は毎朝、赤いバケツを持って水をくみに行きます。ある朝、その井戸のそばに白い羽が落ちていました。羽を最初に見つけた子供の視点から、物語の続きを書いてください。"},
		}
		if routes == "dev" {
			prompts, routes = prompts[:2], "ABCDEFG"
		} else {
			prompts = prompts[2:]
		}
	}
	for i, q := range prompts {
		var baseline prefixTrial
		for pass := range rounds {
			for j := range len(routes) {
				index := j
				if pass != 0 {
					index = len(routes) - 1 - j
				}
				route := routes[index : index+1]
				reset()
				if mode != "short-live" {
					switchKVRoute(t, d, route)
				}
				r := ask(fmt.Sprintf("%s%d.%d%s", prefix, i+1, pass+1, route), q.prompt, q.n, 8)
				if r.reused != 0 || len(r.ids) < 2 {
					t.Fatal("missing independent continuation")
				}
				if pass == 0 && j == 0 {
					baseline = r
				} else {
					baseline.same(t, r)
				}
				for k, p := range r.profiles {
					if prefix == "g" && ((route == "F" || route == "G") != (p["gate_jobs"] != 0) || p["gate"] == 0) {
						t.Fatal("incorrect activation schedule", route, k, p)
					}
					if prefix == "i" {
						batches := uint64(1)
						if k == 0 {
							batches = uint64((q.n + 15) / 16)
						}
						hits, ok := p["input_hits"]
						expected := []uint64{0, 48*batches + 24, 96*batches + 24, 120*batches + 24}
						if !ok || hits != expected[index] {
							t.Fatal("incorrect input reuse", route, k, p)
						}
					}
				}
			}
		}
	}
}

// Sentences repeat deliberately so that every stage is a deterministic
// extension of the previous one. The offline lengths include 3 chat IDs.
func studyPrompts() []string {
	units := []string{
		"丘の時計台で、朝の鐘が鳴った。美咲は青い傘を弟の卓也に渡した。二人は石段を下り、川沿いの道を歩いた。",
		"商店街に着くと、パン屋の前にはもう長い列ができていた。二人は順番を待ちながら、今日の予定を話し合った。",
		"昼過ぎには雨が上がり、雲の隙間から日が差した。卓也は橋の上で立ち止まり、流れる木の葉を目で追った。",
		"日が暮れる前に二人は丘に戻った。西の空は橙色に染まり、時計の長い針が静かに動いていた。",
	}
	tails := []string{
		"風が吹く。水たまりには空の雲が映っていた。午後の静かな町では、路地の向こうで自転車のベルが鳴った。",
		"遠くで犬がほえた。時計の針が午後三時を指していた。午後の静かな町では、路地の向こうで自転車のベルが鳴った。",
		"風が吹く。",
		"風が吹く。坂の下で二人は振り返った。丘の時計台と、その周りの景色を詳しく説明してください。",
	}
	var p strings.Builder
	var prompts []string
	j := 0
	for i, end := range []int{18, 36, 55, 73} {
		for ; j < end; j++ {
			p.WriteString(units[j%len(units)])
		}
		p.WriteString(tails[i])
		prompts = append(prompts, p.String())
	}
	return prompts
}

// Compare both cold and matched-prefix decoding. The route selector is
// available only in the separate study image. On F, C is attention only.
func runAttentionStudy(t *testing.T, d *device, engine string, mode string,
	ask func(string, string, int, int) prefixTrial, reset func()) {
	t.Helper()
	const short = "竹細工の工房で、職人は何を作りますか。"
	smoke, live := mode == "full-smoke", mode == "full-live"
	routes, limit := "AB", 8
	if engine == "F" {
		routes = "ABC"
	}
	if live {
		routes = "L"
	}
	selectRoute := func(c rune) {
		if !live {
			switchKVRoute(t, d, string(c))
		}
	}
	if smoke {
		limit = 2
	}
	var first prefixTrial
	for i, route := range routes {
		reset()
		selectRoute(route)
		r := ask("short"+string(route), short, 14, limit)
		if i == 0 {
			first = r
		} else {
			first.same(t, r)
		}
	}
	if smoke {
		return
	}

	prompts := studyPrompts()
	var reference [4]prefixTrial
	staged := strings.TrimSuffix(routes, "C")
	for i, route := range staged {
		reset()
		selectRoute(route)
		for j, n := range []int{511, 1023, 1535, 2040} {
			limit := 1
			if n == 2040 {
				limit = 8
			}
			r := ask(fmt.Sprintf("grow%d%c", n, route), prompts[j], n, limit)
			if i == 0 {
				reference[j] = r
			} else {
				reference[j].same(t, r)
			}
		}
	}
	long := prompts[3]
	if len(reference[3].ids) < 2 {
		t.Fatal("no continuation")
	}
	orders := []string{"AB", "BA", "AB", "BA", "AB", "BA"}
	if engine == "F" {
		orders = []string{"ABC", "CBA", "BCA", "ACB", "CAB", "BAC"}
	}
	if live {
		orders = []string{"L", "L", "L", "L", "L", "L"}
	}
	for i, order := range orders {
		for _, route := range order {
			selectRoute(route)
			r := ask(fmt.Sprintf("pair%d%c", i+1, route), long, 2040, 8)
			reference[3].same(t, r)
			if r.reused != 2039 {
				t.Fatal("unexpected reuse", r.reused)
			}
		}
	}
	var boundary prefixTrial
	for i, route := range staged {
		selectRoute(route)
		r := ask("limit"+string(route), long+"特に、夕方の空の色も。", 2047, 1)
		if i == 0 {
			boundary = r
		} else {
			boundary.same(t, r)
		}
	}
	reset()
	last := 'B'
	if live {
		last = 'L'
	}
	selectRoute(last)
	first.same(t, ask("return"+string(last), short, 14, 8))
}
