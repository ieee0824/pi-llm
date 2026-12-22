//go:build ignore

// Run from the directory containing check.tsv. All inputs are small records,
// so the table and plot can be regenerated without the checkpoints.
package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"strconv"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func rows(file string) [][]string {
	f, e := os.Open(file)
	must(e)
	defer f.Close()
	r, e := csv.NewReader(f).ReadAll()
	must(e)
	return r[1:]
}
func integer(s string) int { i, e := strconv.Atoi(s); must(e); return i }
func num(s string) float64 { x, e := strconv.ParseFloat(s, 64); must(e); return x }

type point struct {
	n, hit, agree int
	sum           float64
}
type metrics map[string]map[string]*point

func (p point) mean() float64 { return p.sum / float64(p.n) }
func audit(prefix, totals, positions string) metrics {
	refs := map[string][]string{}
	result := metrics{}
	for _, r := range rows(prefix + positions) {
		g, q := r[0], r[1]
		key := q + "/" + r[2]
		if g == "bf16" {
			refs[key] = r
		}
		ref := refs[key]
		if ref == nil || r[3] != ref[3] {
			panic("different target position")
		}
		if result[g] == nil {
			result[g] = map[string]*point{}
		}
		for _, k := range []string{"0", q} {
			if result[g][k] == nil {
				result[g][k] = new(point)
			}
			p := result[g][k]
			p.n++
			p.sum += num(r[5])
			if r[4] == r[3] {
				p.hit++
			}
			if r[4] == ref[4] {
				p.agree++
			}
		}
	}
	for _, r := range rows(prefix + totals) {
		p := result[r[0]][r[1]]
		d := p.mean() - result["bf16"][r[1]].mean()
		if p.n != integer(r[2]) || p.hit != integer(r[3]) || p.agree != integer(r[4]) || math.Abs(p.mean()-num(r[5])) > 2e-8 || math.Abs(d-num(r[6])) > 2e-8 {
			panic("position totals mismatch")
		}
	}
	return result
}
func graphRow(s *bytes.Buffer, y int, label string, mb, delta, same float64, pass bool) {
	color := "#3869a5"
	if pass {
		color = "#09745a"
		fmt.Fprintf(s, `<rect x="30" y="%d" width="1060" height="42" rx="6" fill="#e0f5eb"/>`, y-28)
	}
	fmt.Fprintf(s, `<g transform="translate(0,%d)"><title>%s  %.2f MB  +%.4f nat  %.1f%%</title>
 <text x="58" y="0">%s</text>
 <rect x="189" y="-14" width="%.2f" height="14" fill="%s" rx="3"/>
 <text x="632" text-anchor="end">%.2f</text>
 <rect x="685" y="-14" width="%.2f" height="14" fill="#b96324" rx="3"/>
 <text x="933" text-anchor="end">+%.3f</text>
 <text x="1063" text-anchor="end">%.1f%%</text></g>`, y, label, mb, delta, same, label, mb*0.5, color, mb, delta*155, delta, same)
}
func main() {
	var tab, s bytes.Buffer
	fmt.Fprintln(&tab, "model,group,bytes,targets,correct,agreed,agreement_percent,nll,delta_nll,better_questions,worse_questions,min_delta,max_delta,passes")
	s.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1120 845" width="1120" height="845" role="img" aria-labelledby="title desc">
 <title id="title">Sarashina2.2 の保存容量と日本語の次トークン予測</title>
 <desc id="desc">別の40問の回答410トークンで、倍率を共有する範囲を比べた。容量が300 MB以下で精度の目安も満たしたのは0.5Bの512個単位。</desc>
 <rect width="1120" height="845" fill="#fff"/>
 <style>text{font:18px 'Hiragino Sans','Noto Sans CJK JP',sans-serif;fill:#183049;font-variant-numeric:tabular-nums}.title{font-size:28px;font-weight:700}.caption{font-size:16px;fill:#435974}.model{font-size:21px;font-weight:bold}.label{font-size:16px;fill:#344b63}</style>
 <text class="title" x="45" y="51">Sarashina2.2　保存容量と日本語の次トークン予測</text>
 <text class="caption" x="46" y="86">FMatrix 4bit ＋ rANS　／　別の40問・回答410トークン　／　損失増加は小さいほど元の性能に近い</text>
 <path d="M40 108 H1080" stroke="#c6d3e1"/>
 <g class="label"><text x="54" y="140">倍率共有</text><text x="188" y="140">容量（MB）</text><text x="686" y="140">損失増加（nat）</text><text x="1067" y="140" text-anchor="end">第一候補一致</text></g>`)
	for i, m := range []string{"0.5b", "1b"} {
		audit(m+"/", "quality.csv", "positions.csv")
		data := audit(m+"/", "check.csv", "check-positions.csv")
		if len(data) != 6 || len(data["bf16"]) != 41 || data["bf16"]["0"].n != 410 {
			panic("incomplete validation set")
		}
		sizes := map[string]int{}
		for _, r := range rows("../2026-12-22-sarashina-fmatrix/" + m + "/verify.csv") {
			switch r[0] {
			case "ans":
				sizes["g32"] = integer(r[2])
			case "row-ans":
				sizes["row"] = integer(r[2])
			}
		}
		for _, r := range rows("sweep-" + m + ".csv") {
			sizes["g"+r[0]] = integer(r[1])
		}
		y := 188 + 280*i
		title := []string{"0.5B", "1B"}[i]
		fmt.Fprintf(&s, `<text x="48" y="%d" class="model">%s</text>`, y, title)
		for j, g := range []string{"g32", "g128", "g256", "g512", "row"} {
			p := data[g]["0"]
			delta := p.mean() - data["bf16"]["0"].mean()
			same := 100 * float64(p.agree) / float64(p.n)
			lo, hi := math.Inf(1), math.Inf(-1)
			better, worse := 0, 0
			for q, r := range data[g] {
				if q == "0" {
					continue
				}
				d := r.mean() - data["bf16"][q].mean()
				lo = min(lo, d)
				hi = max(hi, d)
				if d < 0 {
					better++
				} else if d > 0 {
					worse++
				}
			}
			if sizes[g] == 0 {
				panic("missing file size")
			}
			pass := sizes[g] <= 300000000 && delta <= 0.5 && same >= 60
			fmt.Fprintf(&tab, "%s,%s,%d,%d,%d,%d,%.4f,%.9f,%.9f,%d,%d,%.9f,%.9f,%t\n", title, g, sizes[g], p.n, p.hit, p.agree, same, p.mean(), delta, better, worse, lo, hi, pass)
			graphRow(&s, y+40+44*j, []string{"32個", "128個", "256個", "512個", "行単位"}[j], float64(sizes[g])/1e6, delta, same, pass)
		}
		fmt.Fprintf(&s, `<path d="M339 %d v212 M762.5 %d v212" fill="none" stroke="#354355" stroke-width="1.5" stroke-dasharray="4 4"/>`, y+16, y+16)
	}
	s.WriteString(`<path d="M40 736 H1080" stroke="#c6d3e1"/>
 <text x="46" y="773" class="caption">点線は 300 MB と ＋0.5 nat の目安。緑の行は両方の上限を守り、元の第一候補とも60%以上一致した条件。</text>
 <text x="46" y="808" class="caption">同じ正解の履歴を入力して各モデルの BF16 と比較。容量には推論器、トークナイザ、作業領域を含まない。</text></svg>`)
	must(os.WriteFile("comparison.csv", tab.Bytes(), 0644))
	must(os.WriteFile("comparison.svg", s.Bytes(), 0644))
}
