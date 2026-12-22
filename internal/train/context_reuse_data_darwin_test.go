//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	crRoot    = "build/context-reuse/"
	crArchive = "experiments/2026-12-22-context-reuse/"
	crGap     = "この話は、古い日記に残っている。"
)

type crTemplate struct {
	topic, things string
	// X answers question 0. The second clause reverses order of mention.
	facts [2]string
	query [2]string
	other [2]string
	extra [2]string
}

var crTemplates = []crTemplate{
	{"所有", "傘 箱 鍵 本",
		[2]string{"XがYにZを渡した。", "YがXからZを受け取った。"},
		[2]string{"Zを渡したのは", "Zを受け取ったのは"},
		[2]string{"XからYへZが渡った。", "Yの手にZを渡したのはXだ。"},
		[2]string{"Zを手放した人は", "新しくZを持つ人は"}},
	{"移動", "家 村 寺 駅",
		[2]string{"XはZを出たが、Yはそこに残った。", "YはZに残り、Xはそこを出た。"},
		[2]string{"Zを出たのは", "Zに残ったのは"},
		[2]string{"XはZを離れ、Yだけが残った。", "YだけがZにいて、Xはもう出て行った。"},
		[2]string{"もうZにいない人は", "まだZにいる人は"}},
	{"時間", "家に帰った 席に着いた 昼食をとった 仕事を終えた",
		[2]string{"Xの方がYより先にZ。", "Yよりも先にXがZ。"},
		[2]string{"先にZのは", "後からZのは"},
		[2]string{"XがZのはYよりも早かった。", "YがZのはXよりも遅かった。"},
		[2]string{"二人のうち早くZ人は", "二人のうち遅くZ人は"}},
	{"因果", "予定が変わった 会議が延びた 祭りが終わった 試合が始まった",
		[2]string{"Xの提案でZ。Yは無関係だった。", "Yは無関係で、Xの提案でZ。"},
		[2]string{"Z原因を作ったのは", "Zことと無関係なのは"},
		[2]string{"Xの一言でZ。Yは関わっていない。", "Yは関わらず、Xの一言でZ。"},
		[2]string{"Zきっかけを作ったのは", "Z件に関わらなかった人は"}},
}
var crGaps = []string{"", "私はその話を聞いた。", "しばらくの間、誰も話さなかった。", "少し前の出来事を振り返ってみた。"}

type crGroup struct {
	Kind, Topic string
	Names       qPair
	Fact, Gap   string
	Ask         [2]string
}

func (g crGroup) prompt(k int) string {
	return strings.NewReplacer("X", g.Names[k/2], "Y", g.Names[1-k/2]).Replace(g.Fact) + g.Gap + g.Ask[k%2]
}
func (g crGroup) answer(k int) string { return g.Names[(k/2)^(k%2)] }
func (g crGroup) foil(k int) string   { return g.answer(k ^ 1) }

func crMaterial(part string) []crGroup {
	data := namesPairs()
	train := part == "train"
	n, kinds := 16, "ABCDEF"
	if train {
		n, kinds = 64, "ABCD"
	}
	if !slices.Contains([]string{"train", "dev", "test", "reserve"}, part) {
		panic("invalid role data split")
	}
	var rows []crGroup
	for _, k := range kinds {
		id := string(k)
		if k == 'F' {
			id = "E"
		}
		p := slices.Clone(data[part+id])
		rng := rand.New(rand.NewPCG(226177, uint64(id[0])))
		rng.Shuffle(len(p), func(i, j int) { p[i], p[j] = p[j], p[i] })
		for d, h := range crTemplates {
			words := strings.Fields(h.things)
			for i := 0; i < n; i++ {
				pair, gap := p[i], crGap
				if train {
					pair = p[(i+d*n)%len(p)]
					gap = crGaps[(i/8+d)%len(crGaps)]
				}
				f, q := h.facts, h.query
				if k == 'F' {
					f, q = h.other, h.extra
				}
				sub := func(s string) string { return strings.ReplaceAll(s, "Z", words[(i/2+d)%len(words)]) }
				rows = append(rows, crGroup{string(k), h.topic, pair, sub(f[i%2]), gap, [2]string{sub(q[0]), sub(q[1])}})
			}
		}
	}
	return rows
}

func crOrder(seed int) []crGroup {
	a := crMaterial("train")
	r := rand.New(rand.NewPCG(202612221, uint64(seed)))
	// Each block contains exactly 16 scenes from each topic and type.
	for i := 0; i < len(a); i += 64 {
		r.Shuffle(64, func(j, k int) { a[i+j], a[i+k] = a[i+k], a[i+j] })
	}
	var order []crGroup
	for b := 0; b < 4; b++ {
		var panel []crGroup
		for s := 0; s < len(a); s += 64 {
			j := s + 16*b
			panel = append(panel, a[j:j+16]...)
		}
		r.Shuffle(len(panel), func(j, k int) { panel[j], panel[k] = panel[k], panel[j] })
		order = append(order, panel...)
	}
	return order
}
func crHash(v any) string {
	b, err := json.Marshal(v)
	mustWiki(err)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func crValidate(t *testing.T, c pixelCodec) {
	t.Helper()
	if utf8.RuneCountInString(crGap) != 16 {
		t.Fatal("gap")
	}
	known := map[string]bool{}
	pairs := map[qPair]string{}
	prompts := map[string]string{}
	missing := map[rune]bool{}
	for _, part := range []string{"train", "dev", "test", "reserve"} {
		maxN := 0
		rows := crMaterial(part)
		if (part == "train" && len(rows) != ulSteps) || (part != "train" && len(rows) != 384) {
			t.Fatal("count", part, len(rows))
		}
		seen := map[qPair]bool{}
		for j, h := range rows {
			names := namesKey(h.Names)
			if h.Names[0] == h.Names[1] || (pairs[names] != "" && pairs[names] != part) {
				t.Fatal("pair", part, h)
			}
			pairs[names] = part
			seen[names] = true
			first := strings.Index(h.Fact, "X")
			if first < 0 || strings.Index(h.Fact, "Y") < 0 || (first < strings.Index(h.Fact, "Y")) != (j%2 == 0) {
				t.Fatal("order", j, h)
			}
			for _, a := range h.Names {
				if part == "train" {
					known[a] = true
				}
				if part != "train" && known[a] != (h.Kind < "E") {
					t.Fatal("unseen check", h)
				}
			}
			if part == "train" && h.Gap == crGap || part != "train" && h.Gap != crGap {
				t.Fatal("gap", h)
			}
			if h.Ask[0] == h.Ask[1] {
				t.Fatal("query", h)
			}
			for k := range 4 {
				prompt, a := h.prompt(k), h.answer(k)
				if before := prompts[prompt]; before != "" {
					t.Fatal("duplicate", part, h, before, prompt)
				}
				prompts[prompt] = part
				if strings.Count(prompt, a) != 1 || strings.Count(prompt, h.foil(k)) != 1 || strings.ContainsAny(prompt, "XYZ") {
					t.Fatal("ambiguous name", h, prompt)
				}
				if h.answer(k^1) == a || h.answer(k^2) == a || h.answer(k^3) != a {
					t.Fatal("cross", h)
				}
				s := prompt + a + namesStop
				if c.ids != nil {
					for _, ch := range s {
						if _, ok := c.ids[ch]; !ok {
							missing[ch] = true
						}
					}
				}
				maxN = max(maxN, utf8.RuneCountInString(s)-1)
			}
		}
		if maxN > pgLength {
			t.Fatal("long", maxN)
		}
		fmt.Printf("%s groups=%d pairs=%d longest=%d hash=%s\n", part, len(rows), len(seen), maxN, crHash(rows))
	}
	if len(missing) > 0 {
		var z []rune
		for ch := range missing {
			z = append(z, ch)
		}
		slices.Sort(z)
		t.Fatalf("unknown characters %s", string(z))
	}
}

func TestContextReuseData(t *testing.T) {
	crValidate(t, pixelCodec{})
	if os.Getenv("REUSE_DATA") != "1" {
		return
	}
	t.Chdir("../..")
	crValidate(t, pgCodec(t))
	mustWiki(os.MkdirAll(crRoot, 0755))
	var report strings.Builder
	for _, part := range []string{"train", "dev", "test", "reserve"} {
		a := crMaterial(part)
		fmt.Fprintln(&report, part, len(a), crHash(a))
		mustWiki(saveJSON(crRoot+part+".json", a))
	}
	for _, seed := range qSeeds {
		a := crOrder(seed)
		fmt.Fprintln(&report, seed, len(a), crHash(a))
	}
	mustWiki(os.WriteFile(crRoot+"input.txt", []byte(report.String()), 0644))
}
