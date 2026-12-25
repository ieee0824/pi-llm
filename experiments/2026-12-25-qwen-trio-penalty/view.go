package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
)

// A standalone, offline view. Answers are untrusted text. html/template
// escapes all of them and no part of an answer is used as script or CSS.
//
//go:embed report.html.tmpl
var pageSource string

type displayRow struct {
	Label, Speed, Rep, Common, Acceptance, EOS, Seconds, First, SpeedDelta string
	Duplicates, Windows, Loops, Count                                      int
}
type displaySegment struct{ X, Width int }
type displayAnswer struct {
	Label, Text, End, Speed, Rep, First, Total, Acceptance string
	Length, Duplicates, Windows, Period, Span              int
	Marks                                                  []displaySegment
}
type displayPrompt struct {
	Ord, Common int
	Prompt      string
	Answers     []displayAnswer
}
type displaySet struct {
	ID, Title, About string
	Comparison       string
	Rows             []displayRow
	Items            []displayPrompt
}

var labels = []string{"A　補正なし", "B　既出ID 1.05", "C　既出ID 1.10", "D　4個組 1.20"}

func percent(n, d int) string { return fmt.Sprintf("%.2f%%", 100*ratio(n, d)) }

func marks(ids []int) (out []displaySegment) {
	seen := map[[4]int]bool{}
	for i := 3; i < len(ids); i++ {
		key := [4]int(ids[i-3 : i+1])
		if seen[key] {
			last := len(out) - 1
			if last >= 0 && out[last].X+out[last].Width == i {
				out[last].Width++
			} else {
				out = append(out, displaySegment{i, 1})
			}
		}
		seen[key] = true
	}
	return
}

func pageSet(id, title, about string, sets ...map[string]answer) displaySet {
	set := displaySet{ID: id, Title: title, About: about}
	var totals [4]group
	var lower int
	var longDup, longCount [4]int
	for q := 1; q <= len(sets[0])/4; q++ {
		key := fmt.Sprintf("%d-", q)
		item := displayPrompt{Ord: q, Prompt: sets[0][key+"A"].prompt, Common: 256}
		ad, an := rep4(sets[0][key+"A"].ids)
		for _, c := range "ABCD" {
			item.Common = min(item.Common, len(sets[0][key+string(c)].ids))
		}
		for i, c := range "ABCD" {
			name := key + string(c)
			a := sets[0][name]
			var timing group
			for _, s := range sets {
				timing.add(s[name], item.Common)
				totals[i].add(s[name], item.Common)
			}
			d, n := rep4(a.ids)
			if c == 'D' && d*an < ad*n {
				lower++
			}
			ld, ln := rep16(a.ids)
			longDup[i] += ld
			longCount[i] += ln
			period, span := loop(a.ids)
			end := "上限"
			if a.s["eos"] == 1 {
				end = "自然終了"
			}
			item.Answers = append(item.Answers, displayAnswer{
				Label: labels[i], Text: a.text, End: end,
				Speed: fmt.Sprintf("%.2f", 1e6*ratio(timing.steps, timing.us)),
				Rep:   percent(d, n), Length: len(a.ids), Duplicates: d, Windows: n,
				First:      fmt.Sprintf("%.2f", 1e-6*ratio(timing.first, timing.count)),
				Total:      fmt.Sprintf("%.2f", 1e-6*ratio(timing.total, timing.count)),
				Acceptance: fmt.Sprintf("%d/%d", a.s["verified"], a.s["proposed"]),
				Period:     period, Span: span, Marks: marks(a.ids),
			})
		}
		set.Items = append(set.Items, item)
	}
	base := ratio(totals[0].steps, totals[0].us)
	a, d := totals[0], totals[3]
	if a.dup > 0 && longCount[0] > 0 && longCount[3] > 0 && a.steps > 0 {
		set.Comparison = fmt.Sprintf("Dの反復率がAを下回ったのは%d問中%d問。全体の反復率は%sから%sに変わり、速度はAの%.1f%%でした。16トークンの長い並びで数えた重複率はAで%s、Dで%sです。",
			len(set.Items), lower, percent(a.dup, a.windows), percent(d.dup, d.windows), 100*ratio(d.steps, d.us)/base,
			percent(longDup[0], longCount[0]), percent(longDup[3], longCount[3]))
	}
	for i, g := range totals {
		// The second run verifies determinism. Show each prompt only once
		// in all quality denominators. Timings are pooled over both runs.
		copies := len(sets)
		speed := ratio(g.steps, g.us)
		row := displayRow{Label: labels[i], Count: g.count / copies,
			Speed: fmt.Sprintf("%.2f", 1e6*speed), Rep: percent(g.dup, g.windows),
			Common: percent(g.prefixDup, g.prefixWindows), Acceptance: percent(g.hits, g.proposed),
			EOS: fmt.Sprintf("%d/%d", g.eos/copies, g.count/copies), Loops: g.loops / copies,
			Seconds:    fmt.Sprintf("%.2f", 1e-6*ratio(g.total, g.count)),
			First:      fmt.Sprintf("%.2f", 1e-6*ratio(g.first, g.count)),
			Duplicates: g.dup / copies, Windows: g.windows / copies,
			SpeedDelta: fmt.Sprintf("%+.1f%%", 100*(speed/base-1))}
		if i == 0 {
			row.SpeedDelta = "基準"
		}
		set.Rows = append(set.Rows, row)
	}
	return set
}

func writePage(out string, d map[string]map[string]answer) {
	var sets []displaySet
	if d["check2"] != nil {
		sets = append(sets, pageSet("check", "確認用の8問", "コード4問と説明4問。各問を2巡し、条件の順序を逆にしても上位2件のIDと点数が一致しました。時間は2巡を合算し、反復率は同じ8問を一度だけ数えています。", d["check1"], d["check2"]))
	} else if d["check1"] != nil {
		sets = append(sets, pageSet("check", "確認用の8問（1巡目）", "コード4問と説明4問。条件の順序を反転して測る前の暫定値です。", d["check1"]))
	}
	if d["dev"] != nil {
		sets = append(sets, pageSet("dev", "手元で試した4問", "元の会話で試した順の4問。1問ずつ独立に送り、各条件を1回測りました。「x86 asmは？」に前の質問は付けていません。", d["dev"]))
	}
	if len(sets) == 0 {
		return
	}
	t := template.Must(template.New("qwen").Parse(pageSource))
	var buf bytes.Buffer
	if err := t.Execute(&buf, sets); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(out, "report.html"), buf.Bytes(), 0644); err != nil {
		panic(err)
	}
}
