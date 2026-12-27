//go:build ignore

// Screen the exploratory one-pass measurements. This does not establish
// efficacy. The assembled candidate must face paired and unseen questions.
package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

type band struct {
	id, trial    string
	areas, names []string
}
type entry struct {
	data map[string]float64
}

func (e entry) cost(cols []string) float64 {
	var result float64
	for _, c := range cols {
		x, ok := e.data[c]
		if !ok || x <= 0 {
			panic("no data " + c)
		}
		result += x
	}
	return result
}
func table(path string) map[string]entry {
	f, err := os.Open(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, err := r.ReadAll()
	if err != nil {
		panic(err)
	}
	tab := map[string]entry{}
	for _, row := range rows[1:] {
		if row[1] != "D" || row[2] != "0" {
			continue
		}
		if row[3] != "4" || row[4] != "839" || row[8] != "320" || row[9] != "223" {
			panic("not the unchanged dev route " + row[0])
		}
		if _, ok := tab[row[0]]; ok {
			panic("duplicate " + row[0])
		}
		d := map[string]float64{}
		for i := range row {
			if i < 2 {
				continue
			}
			d[rows[0][i]], err = strconv.ParseFloat(row[i], 64)
			if err != nil {
				panic(err)
			}
		}
		tab[row[0]] = entry{d}
	}
	return tab
}

// Additional screens have one pass per variant. Keep FFN down and
// miscellaneous time separate from the larger original aggregates.
func readParts(dir, trial string, entries map[string]entry) {
	f, e := os.Open(dir + "/" + trial + "-parts.tsv")
	if e != nil {
		panic(e)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	rows, e := r.ReadAll()
	if e != nil {
		panic(e)
	}
	for _, row := range rows[1:] {
		if row[1] != "D" || row[2] != "1" || row[3] != "839" {
			panic("expected one unchanged D run: " + trial)
		}
		tab := entries[row[0]]
		for j, label := range rows[0] {
			if label != "ms_gate_up" && label != "ms_down" && label != "ms_misc" && label != "ms_out" {
				continue
			}
			if _, ok := tab.data[label]; ok {
				panic("duplicate counter")
			}
			v, e := strconv.ParseFloat(row[j], 64)
			if e != nil {
				panic(e)
			}
			tab.data[label] = v
		}
	}
}
func main() {
	extra := len(os.Args) > 2 && os.Args[2] == "extra"
	if !extra && len(os.Args) != 2 {
		panic("usage: go run select.go tables [extra [trial...]]")
	}
	ffn := []string{"ms_ffn"}
	input := []string{"ms_ffn", "ms_qkv_o"}
	head := []string{"ms_head"}
	// Simplest option first within each set, only used inside a 0.10 pp tie.
	conditions := []band{
		{"H1a", "aux", ffn, strings.Fields("bank1 bank2 banks")},
		{"H1b", "aux", input, strings.Fields("borrow prefetch inputs")},
		{"H1c", "aux", input, []string{"clean"}},
		{"H1d", "aux", []string{"ms_qkv_o"}, strings.Fields("qkv o project")},
		{"H1e", "aux", ffn, strings.Fields("tile feed")},
		{"H1fg", "aux", []string{"ms_attn"}, strings.Fields("stable3 stable rotate steady")},
		{"H1h", "aux", head, []string{"head"}},
		{"H1ij", "lanes", ffn, strings.Fields("condense alternate halves")},
		{"H1k", "lanes", ffn, strings.Fields("stripe1 stripe2")},
		{"H1l", "scans", head, strings.Fields("ranked bands scores")},
	}
	controls := map[string]string{}
	header := "hypothesis\tcontrol\tvariant\trate\ttime_save_pct\tsection\tsection_save_ms\tfirst_delta_pct\ttest_twice\tcombine"
	if extra {
		controls = map[string]string{"H1n-input": "prefetch", "H1u": "steady", "H1x": "mix5", "H1y": "borrow"}
		controls["H8"] = "steady"
		controls["H11b"] = "mix5"
		controls["H12b"] = "mix5"
		controls["H13"] = "steady"
		controls["H14a"] = "mix5"
		controls["H14b"] = "mixangle"
		controls["H15b"] = "mix5"
		controls["H18"] = "overfeed"
		controls["H20"] = "overfeed"
		attn := []string{"ms_attn"}
		down := []string{"ms_down"}
		conditions = []band{
			{"H1m", "prefix", down, strings.Fields("prefix8 prefix12 prefix16")},
			{"H1n-input", "hints", input, strings.Fields("lines64 lines128 lines192")},
			{"H1n-output", "hints", input, strings.Fields("fetch0 fetch32 fetch64 fetch128")},
			{"H1o", "cluster", ffn, strings.Fields("cluster12 cluster1 cluster2 cluster3 cluster4 cluster6")},
			{"H1p", "vocab", head, strings.Fields("rankread pickread vocabread")},
			{"H1q", "touch", ffn, strings.Fields("touch32 touch64 early32 early64 early96 early128")},
			{"H1r", "cover", attn, strings.Fields("cover cover3 flowkv")},
			{"H1s", "lex", head, strings.Fields("lex lexread")},
			{"H1j-pair", "duplex2", ffn, strings.Fields("alternate2 halves2")},
			{"H1t", "sums", []string{"ms_misc"}, strings.Fields("sums accum mac")},
			{"H1u", "order", attn, strings.Fields("order1 order2 order3")},
			{"H1v", "stream", down, strings.Fields("hint64 hint32")},
			{"H1m-more", "prefixmore", down, strings.Fields("prefix16 prefix18 prefix20 prefix22 prefix24 prefix28")},
			{"H1w", "fringe", ffn, []string{"fringe"}},
			{"H1x", "tune", ffn, strings.Fields("batch64 batch128 batch384 batch512 batch768 batch1152")},
			{"H1y", "solo", down, strings.Fields("solo12 solo20 solo28")},
			{"H1z", "range", input, strings.Fields("fetch96 fetch128 fetch160 fetch192 fetch224 fetch256 fetch320 fetchc fetchm")},
			{"H6", "peel", ffn, strings.Fields("peelcopy peellong peel")},
			{"H7", "residual", []string{"ms_ffn", "ms_qkv_o", "ms_rest"}, strings.Fields("addo adddown addboth addnear")},
			{"H8", "queues", attn, strings.Fields("flowkv kvpair kvburst")},
			{"H9", "rotary", attn, strings.Fields("angles heads scatter turnmix")},
			{"H11a", "cascade", ffn, strings.Fields("cascade")},
			{"H11b", "cascade", ffn, strings.Fields("overfeed")},
			{"H12a", "short", ffn, strings.Fields("shortback leadback four paired unrolled")},
			{"H12b", "short", ffn, strings.Fields("shortmix")},
			{"H13", "fan", attn, strings.Fields("fan10 fan12")},
			{"H14a", "bridge", []string{"ms_attn", "ms_out"}, strings.Fields("bridge bridgepld")},
			{"H14b", "bridge", []string{"ms_attn", "ms_out"}, []string{"turnbridge"}},
			{"H15a", "ahead", down, []string{"ahead8"}},
			{"H15b", "ahead", down, []string{"mix8"}},
			{"H17", "warm", ffn, strings.Fields("linewarm spanwarm downwarm matwarm")},
			{"H18", "fill", []string{"ms_ffn", "ms_qkv_o", "ms_attn", "ms_head"}, strings.Fields("fill16 fill32 fillarm")},
			{"H20", "panel", ffn, strings.Fields("panel256 panelreg")},
		}
		header = strings.Replace(header, "control", "trial\tcontrol", 1)
	}
	fmt.Println(header)
	for _, group := range conditions {
		if extra && len(os.Args) > 3 && !slices.Contains(os.Args[3:], group.trial) {
			continue
		}
		d := table(os.Args[1] + "/" + group.trial + ".tsv")
		if extra {
			readParts(os.Args[1], group.trial, d)
		}
		control := controls[group.id]
		if control == "" {
			control = "old"
		}
		ref := d[control]
		base := ref.cost([]string{"decode_us"})
		type delta struct {
			name                 string
			sectionName          string
			save, section, first float64
			ok                   bool
		}
		var list []delta
		var top float64
		for _, v := range group.names {
			e := d[v]
			areas := group.areas
			switch v {
			case "spanwarm", "linewarm":
				areas = []string{"ms_gate_up"}
			case "downwarm":
				areas = []string{"ms_down"}
			}
			save := 100 * (1 - e.cost([]string{"decode_us"})/base)
			section := ref.cost(areas) - e.cost(areas)
			first := 100 * (e.cost([]string{"first_s"})/ref.cost([]string{"first_s"}) - 1)
			ok := save > .20 && section > 0 && first <= 5
			// Also compare against the corresponding parent kernel.
			if prior := map[string]string{"cover3": "stable3", "flowkv": "steady", "lexread": "pickread", "cascade": "peel"}[v]; prior != "" {
				prev := d[prior]
				ok = ok && prev.cost(areas) > e.cost(areas) && prev.data["decode_us"] > e.data["decode_us"]
			}
			if ok {
				top = max(top, save)
			}
			list = append(list, delta{v, strings.Join(areas, "+"), save, section, first, ok})
		}
		selected := false
		for _, x := range list {
			chosen := !selected && x.ok && x.save >= top-.10
			selected = selected || chosen
			label := group.trial
			if extra {
				label += "\t" + control
			}
			fmt.Printf("%s\t%s\t%s\t%.6f\t%.5f\t%s\t%.5f\t%.4f\t%t\t%t\n", group.id, label, x.name, d[x.name].data["tok_s"], x.save, x.sectionName, x.section, x.first, x.save > 1, chosen)
		}
	}
}
