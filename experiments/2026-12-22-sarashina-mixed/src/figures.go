//go:build sarafm

package main

import (
	"bytes"
	"fmt"
	"html"
	"math"
	"os"
	"slices"
	"strings"
)

type chart struct{ bytes.Buffer }

func (c *chart) emit(format string, v ...any) { fmt.Fprintf(&c.Buffer, format+"\n", v...) }
func (c *chart) label(x, y, size int, anchor, color, text string) {
	c.emit("<text x='%d' y='%d' font-size='%d' text-anchor='%s' fill='%s'>%s</text>", x, y, size, anchor, color, html.EscapeString(text))
}

const ink = "#192d41"
const muted = "#516476"
const blue = "#145d87"
const accent = "#087659"

func (c *chart) start(w, h int, title, subtitle string) {
	c.emit("<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 %d %d' width='%d' height='%d' role='img' aria-labelledby='title'>", w, h, w, h)
	c.emit("<title id='title'>%s</title><rect width='100%%' height='100%%' fill='#fcfcfb'/><g font-family='system-ui, Hiragino Sans, sans-serif'>", html.EscapeString(title))
	c.label(32, 44, 24, "start", ink, title)
	c.label(32, 75, 15, "start", muted, subtitle)
}
func (c *chart) save(file string) {
	c.emit("</g></svg>")
	check(os.WriteFile(path(file+".svg"), c.Bytes(), 0644))
}
func (c *chart) cell(x, y, width, g int) {
	colors := []string{"#123d67", "#185985", "#187895", "#53afa9", "#7dc9bc", "#b2dbce", "#d4e9de", "#edede3", "#f4d7bc"}
	idx := slices.Index(choices, g)
	bg, fg := colors[idx], ink
	if idx < 3 {
		fg = "#ffffff"
	}
	label := fmt.Sprint(g)
	if g < 0 {
		label = "行"
	}
	c.emit("<rect x='%d' y='%d' width='%d' height='27' rx='4' fill='%s'/>", x, y, width, bg)
	c.label(x+width/2, y+19, 14, "middle", fg, label)
}
func allocation(name string) {
	var c chart
	p := recorded(name)
	c.start(1090, 1090, "倍率を共有する重みの数　｜　"+name, "濃い青ほど細かく量子化。「行」はタイル内の1行で共有。層別版は層全体に同じ幅を選んだ対照。")
	c.emit("<g transform='translate(30 0)'>")
	header := []string{"層", "層別版", "Q", "K", "V", "O", "Gate", "Up", "Down"}
	block := recorded("block")
	for j, s := range header {
		c.label(77+103*j, 114, 15, "middle", ink, s)
	}
	for l := range 24 {
		y := 126 + 30*l
		c.label(77, y+19, 14, "middle", ink, fmt.Sprint(l+1))
		c.cell(135, y, 90, block.width(layerKeys(l)[0], 0))
		for j, key := range layerKeys(l) {
			c.cell(238+j*103, y, 90, p.width(key, 0))
		}
	}
	c.label(32, 884, 17, "start", ink, "語彙表をトークンID順に25分割　｜　1区間は4,096行")
	for k, label := range []string{"入力", "出力"} {
		y := 920 + k*52
		c.label(32, y+19, 14, "start", ink, label)
		for j := range 25 {
			x := 94 + 36*j
			if k == 0 {
				c.label(x+17, y-7, 11, "middle", muted, fmt.Sprint(j+1))
			}
			c.cell(x, y, 34, p.width([]string{emb, head}[k], j))
		}
	}
	c.label(32, 1046, 14, "start", muted, "Sarashina2.2-0.5B-Instruct-v0.1　｜　各行列は4bit、正規化係数はBF16。層番号は1始まり。")
	c.emit("</g>")
	c.save("allocation")
}

func accuracy(winner, matrix, diagnostic string) {
	type datum struct {
		value, low, high float64
		r                results
	}
	var names []string
	all := map[string]datum{}
	title := map[string]string{"g512": "一律 512", "g448": "一律 448", "control": "均等配分", "weight": "重みの誤差のみ", "block": "層別", "block-vocab": "層別＋語彙区間", "g256": "一律 256（超過）"}
	if title[diagnostic] == "" {
		title[diagnostic] = "40問の損失で選抜"
	}
	title[matrix] = "行列別"
	title["small-"+winner] = "同梱版の重み"
	title["iso-"+winner] = "前回と同じ上限"
	title[winner] = "選抜版"
	lo, hi := 0., 0.
	for _, row := range csvRows(path("test", "intervals.csv")) {
		if row[0] != "bf16" {
			continue
		}
		name := row[1]
		names = append(names, name)
		pt := datum{-fOf(row[5]), -fOf(row[7]), -fOf(row[6]), loadResults("test", name)}
		lo = min(lo, pt.low)
		hi = max(hi, pt.high)
		all[name] = pt
	}
	const h = 1080
	var c chart
	c.start(1080, h, "次トークンの予測損失　｜　ゼロで元モデルと同じ、左ほど低い", "ELYZA-tasks-100 の参照回答 7,904 位置。点は全位置の平均差、線は質問単位の95%区間。")
	c.label(32, 132, 15, "start", muted, "条件")
	c.label(287, 132, 15, "end", muted, "重み MB")
	c.label(526, 132, 15, "middle", muted, "圧縮版の損失 − BF16の損失（nat / トークン）")
	c.label(825, 132, 15, "end", muted, "損失差")
	c.label(935, 132, 15, "end", muted, "正解率")
	c.label(1048, 132, 15, "end", muted, "一致率")
	c.emit("<path d='M32 150 H1048 M32 950 H1048' stroke='#ccd7dc'/>")
	step := math.Ceil((hi-lo)/5*50) / 50
	lo = math.Floor(lo/step) * step
	hi = math.Ceil(hi/step) * step
	pos := func(z float64) int { return 326 + int(math.Round((z-lo)*402/(hi-lo))) }
	for j := 0; j < 12; j++ {
		tick := lo + float64(j)*step
		if tick > hi+1e-9 {
			break
		}
		x := pos(tick)
		col := "#d6dfe2"
		if math.Abs(tick) < 1e-9 {
			col = ink
			tick = 0
		}
		c.emit("<path d='M%d 150 V950' stroke='%s'/>", x, col)
		c.label(x, 975, 14, "middle", muted, fmt.Sprintf("%.2f", tick))
	}
	for i, name := range names {
		y := 150 + (2*i+1)*400/len(names)
		d := all[name]
		col := blue
		if name == winner {
			col = accent
		}
		if d.r.size > budget {
			col = "#a15124"
		}
		label := title[name]
		if label == "" {
			label = name
		}
		c.label(32, y+5, 17, "start", col, label)
		c.label(287, y+5, 16, "end", ink, fmt.Sprintf("%.3f", float64(d.r.size)/1e6))
		c.emit("<path d='M%d %d H%d' stroke='%s' stroke-width='4' stroke-linecap='round'/><circle cx='%d' cy='%d' r='7' fill='%s'/>", pos(d.low), y, pos(d.high), col, pos(d.value), y, col)
		c.label(825, y+5, 16, "end", ink, fmt.Sprintf("%+.4f", d.value))
		c.label(935, y+5, 16, "end", ink, fmt.Sprintf("%.2f%%", 100*float64(d.r.all.correct)/float64(d.r.all.n)))
		c.label(1048, y+5, 16, "end", ink, fmt.Sprintf("%.2f%%", 100*float64(d.r.all.agree)/float64(d.r.all.n)))
	}
	c.label(32, 1018, 15, "start", muted, "正解率は参照回答の次トークンを当てた割合。一致率はBF16と同じ第一候補を選んだ割合。")
	c.label(32, 1047, 15, "start", muted, "別の40問で予測分布が最も近い版を選抜。参照文を与えた予測であり、公式の自由回答スコアとは異なる。")
	c.save("accuracy")
}
func init() {
	actions["figures"] = func(args []string) {
		require(len(args) == 3 && !strings.Contains(args[0], "/"), "figures winner matrix diagnostic")
		allocation(args[0])
		accuracy(args[0], args[1], args[2])
	}
}
