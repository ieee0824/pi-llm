package replay

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed dashboard.html
var dashboard string

type section struct{ ID, Title, Metric, Info string }

var sections = []section{
	{"mix4", "専門モデルの混合", "正解率", "A は単一、B は均等混合、C は学習配分、D は学習配分とKV共有。異種864問のうち432問は3種類すべてを使う。同じ入力を3シードで評価。「MLX との一致率」は正誤を問わず同じ答えを返した割合。"},
	{"phrase", "短文生成", "全文", "固定書式の960問、正解文48種類。time_shift の3条件のみ保存した重みから生成し直す。"},
	{"kin", "関係の合成", "正解率", "所有・親・場所の12経路、各144問。正解経路に学習対象外のペアを最低1つ含む。"},
	{"recurrent", "再帰計算", "最終色", "全文から再帰的に推論した予測を、交換を順番に再現して採点。各条件240場面。"},
	{"multi", "複数人の交換", "最終色", "各場面で全員に質問。step と rotate は1段階の出力表を逆順に適用。trace は3人2回のみ。"},
	{"identity", "人物の同一性", "pair", "未知の人物6組、各96問。単独照合は24問、全組は既知のペアを含む15,840問。"},
	{"relations", "2人の交換", "pair", "pair は未知の人物ペア、color は未知の人物と色の組、both は両方未知。幅32は1シードのみ。"},
	{"context", "文脈の長さ", "NLL", "NLL と PPL は低いほど良い。選択課題は同点を0.5点で集計。差分は同一位置を対応させた95%区間。"},
	{"paired", "100Mと45M", "正解率", "同じ128区間、各63トークン。差は45Mから100Mを引いた値。上下限は区間単位の5,000回再標本化。"},
	{"hardware", "Pi 実機速度", "トークン/秒", "既存の実機ログを再集計。4件合計は起動時を除いた総生成数をPiの計測時間の合計で割った値。USB転送時間は含まない。"},
}

type group struct {
	Experiment, Metric, Condition, Model, Source string
	Trials                                       []record
	Mean, Low, High                              float64
}

func (p *report) groups() []group {
	var out []group
	ids := map[[4]string]int{}
	for _, r := range p.Records {
		k := [4]string{r.Experiment, r.Metric, r.Condition, r.Model}
		i, ok := ids[k]
		if !ok {
			i = len(out)
			ids[k] = i
			out = append(out, group{Experiment: r.Experiment, Metric: r.Metric, Condition: r.Condition, Model: r.Model, Source: r.Source, Low: r.Value, High: r.Value})
		}
		g := &out[i]
		for _, prev := range g.Trials {
			require(prev.Seed != r.Seed, "duplicate row %v %s", k, r.Seed)
		}
		require(r.Source == g.Source, "mixed sources %v", k)
		g.Trials = append(g.Trials, r)
		g.Mean += r.Value
		g.Low = min(g.Low, r.Value)
		g.High = max(g.High, r.Value)
	}
	for i := range out {
		g := &out[i]
		g.Mean /= float64(len(g.Trials))
		sort.Slice(g.Trials, func(i, j int) bool { return g.Trials[i].Seed < g.Trials[j].Seed })
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Experiment != b.Experiment {
			return a.Experiment < b.Experiment
		}
		return a.Metric < b.Metric
	})
	return out
}
func (p *report) write(dir string) {
	groups := p.groups()
	sort.SliceStable(p.Samples, func(i, j int) bool {
		a, b := p.Samples[i], p.Samples[j]
		if a.Experiment != b.Experiment {
			return a.Experiment < b.Experiment
		}
		if a.Condition != b.Condition {
			return a.Condition < b.Condition
		}
		return a.Model < b.Model
	})
	var md, buf bytes.Buffer
	w := csv.NewWriter(&buf)
	check(w.Write(strings.Fields("experiment metric condition model seed hits total value source")))
	md.WriteString("# 過去の実験の再評価\n\n[比較画面](index.html) ・ [試行別 CSV](scores.csv) ・ [集計 JSON](summary.json)\n\n各試行を等しい重みで平均。最小・最大は試行の範囲。再実行は重みから生成、再採点は保存予測や観測値から計算、記録値は既存の集計を使用。正解率は百分率。\n")
	for _, s := range sections {
		fmt.Fprintf(&md, "\n## %s\n\n%s\n\n|指標|条件|方式|平均|最小|最大|試行別（seed 順）|根拠|\n|---|---|---|---:|---:|---:|---|---|\n", s.Title, s.Info)
		for _, g := range groups {
			if g.Experiment != s.ID {
				continue
			}
			var values []string
			for _, r := range g.Trials {
				h, n := "", ""
				v := fmt.Sprintf("%.5f", r.Value)
				if r.Total > 0 {
					h, n = strconv.Itoa(r.Hits), strconv.Itoa(r.Total)
					v = h + "/" + n
				}
				if r.Seed != "" {
					v = r.Seed + "＝" + v
				}
				values = append(values, v)
				check(w.Write([]string{r.Experiment, r.Metric, r.Condition, r.Model, r.Seed, h, n, strconv.FormatFloat(r.Value, 'g', -1, 64), r.Source}))
			}
			fmt.Fprintf(&md, "|%s|%s|%s|%.5f|%.5f|%.5f|%s|%s|\n", g.Metric, g.Condition, g.Model, g.Mean, g.Low, g.High, strings.Join(values, "、"), g.Source)
		}
	}
	w.Flush()
	check(w.Error())
	b, e := json.Marshal(struct {
		Sections []section
		Groups   []group
		Samples  []sample
	}{sections, groups, p.Samples})
	check(e)
	check(os.MkdirAll(dir, 0755))
	for _, v := range []struct {
		name string
		data []byte
	}{{"scores.csv", buf.Bytes()}, {"summary.md", md.Bytes()}, {"summary.json", b}, {"index.html", []byte(strings.Replace(dashboard, "/*DATA*/", string(b), 1))}} {
		check(os.WriteFile(filepath.Join(dir, v.name), v.data, 0644))
	}
	fmt.Printf("%d experiments, %d rows, %d groups verified. Open %s/index.html\n", len(sections), len(p.Records), len(groups), dir)
}
func Run(generate Generate, predict Predict) (err error) {
	defer guard(&err)
	p := loadReport()
	p.context()
	p.paired()
	p.hardware()
	p.boxes()
	p.swaps()
	p.kin(predict)
	p.diary(generate)
	p.write("build/reports")
	return nil
}
