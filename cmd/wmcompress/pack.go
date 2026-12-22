package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

type variant struct {
	Name    string
	Method  byte
	Eighths int
	Seed    uint64
}

func (v variant) folded() bool { return strings.HasPrefix(v.Name, "F") }
func (v variant) suffix() string {
	if v.folded() {
		return "-fold"
	}
	return ""
}
func (v variant) raw() string {
	if v.Name == "I8" {
		return source
	}
	return work + v.Name + ".bin"
}
func (v variant) file() string {
	if v.Method == 0 {
		return v.raw()
	}
	return work + v.Name + ".wm4"
}

func variants(which string) []variant {
	all := []variant{{Name: "I8"}, {Name: "Q4", Method: 'D'}, {Name: "Z4", Method: 'Z'}}
	for i, p := range []string{"37.5", "50", "62.5", "75"} {
		for _, m := range []byte{'M', 'W', 'R'} {
			v := variant{Name: string(m) + p, Method: m, Eighths: i + 3}
			if m == 'R' {
				v.Seed = 42
			}
			all = append(all, v)
		}
	}
	for _, s := range []uint64{77, 123} {
		all = append(all, variant{fmt.Sprintf("R50-%d", s), 'R', 4, s})
	}
	all = append(all, variant{Name: "F8"}, variant{Name: "F4", Method: 'D'}, variant{Name: "FW50", Method: 'W', Eighths: 4})
	if which == "all" {
		return all
	}
	for _, v := range all {
		if v.Name == which {
			return []variant{v}
		}
	}
	check(fmt.Errorf("unknown variant %q", which))
	return nil
}

type info struct {
	Name                  string
	Bytes                 int
	SHA256, DecodedSHA256 string
	Stats                 prepare.WM4Stats
}

func metadata(v variant) info {
	var m info
	check(json.Unmarshal(read(work+v.Name+".json"), &m))
	require(m.Name == v.Name, "wrong variant %s", m.Name)
	return m
}

func splitModel(id string) (string, string) {
	for _, format := range []string{"block", "fm", "row"} {
		if name, ok := strings.CutSuffix(id, "-"+format); ok {
			return name, format
		}
	}
	return id, ""
}

func pack(which string) {
	which, format := splitModel(which)
	require(which != "all" || format == "", "use pack all followed by repack or rows")
	raw := read(source)
	require(sha(raw) == "7d03339fc60edebf1baf7c524369c09019f8db0b8ebde9fae984d4528cf89f20", "hundred checkpoint mismatch")
	var model *prepare.WM4
	var folded bool
	var energy []byte
	for _, v := range variants(which) {
		require(v.Method != 0 || format == "", "INT8 model cannot be grouped")
		if model == nil || folded != v.folded() {
			var err error
			folded = v.folded()
			model, err = prepare.NewWM4(raw, folded)
			check(err)
			if folded {
				write("F8.bin", model.INT8())
			}
			energy = nil
		}
		if v.Method == 'W' && energy == nil {
			file := source
			if folded {
				file = work + "F8.bin"
			}
			cases := read(record + "calibrate.u16")
			require(sha(cases) == "b89eb5d8822b5031ec264bf2bbdee9e0efb788c8ed3b20509e953c61ffcefa4f", "calibration rows changed")
			energy = native("score"+v.suffix(), "calibrate", file, cases)
			write("energy"+v.suffix()+".f64", energy)
		}
		data, decoded := model.INT8(), model.INT8()
		var st prepare.WM4Stats
		if v.Method != 0 {
			var err error
			data, decoded, st, err = model.Pack(v.Method, v.Eighths, v.Seed, energy)
			check(err)
			write(v.Name+".wm4", data)
			write(v.Name+".bin", decoded)
		}
		m := info{v.Name, len(data), sha(data), sha(decoded), st}
		saveJSON(v.Name+".json", m)
		zero := "n/a"
		if st.FFN != 0 {
			zero = fmt.Sprintf("%.3f%%", 100*float64(st.Zeros)/float64(st.FFN))
		}
		fmt.Printf("%-8s %10d bytes   FFN zero %s   decoded %.12s\n", v.Name, m.Bytes, zero, m.DecodedSHA256)
		if format != "" {
			p := packAs(v.Name, format, data)
			checkImage(v, p.ID, p.SHA256)
		}
	}
}

var comparison = []string{"Q4", "W37.5", "W50", "W62.5", "W75", "F4", "FW50"}
var rowComparison = []string{"Q4", "W50", "F4", "FW50"}

type packing struct {
	ID     string
	Bytes  int
	SHA256 string
	prepare.WM4Cost
}

func packAs(name, format string, original []byte) packing {
	id := name + "-" + format
	p, s, err := prepare.RepackWM4(original, format)
	check(err)
	write(id+".wm4", p)
	fmt.Printf("%-12s %d B  %d terms (%d sign)  %d/%d groups copied\n", id, len(p), s.Terms, s.SignOnly, s.Modes[2], s.Groups)
	return packing{id, len(p), sha(p), s}
}

func repack(row bool) {
	var packs []packing
	models, formats, dest := comparison, []string{"block", "fm"}, "packed.json"
	if row {
		models, formats, dest = rowComparison, []string{"row"}, "row.json"
	}
	for _, name := range models {
		v := variants(name)[0]
		original := read(v.file())
		require(sha(original) == metadata(v).SHA256, "invalid WM4 for %s", name)
		for _, format := range formats {
			packs = append(packs, packAs(name, format, original))
		}
	}
	saveJSON(dest, packs)
}

func bank() {
	// This image contains exactly the weights verified in the comparison.
	const verified = "experiments/2026-12-22-hundred-"
	hashes := string(read(verified+"fmatrix/verify.csv")) + string(read(verified+"rowpatch/row-verify.csv"))
	all := map[string][]byte{}
	for _, id := range []string{"Q4", "Q4-row", "W50", "W50-fm"} {
		b := read(work + id + ".wm4")
		require(strings.Contains(hashes, "\n"+id+","+sha(b)+","), "unknown %s weights", id)
		all[id] = b
	}
	overlay, err := prepare.WM4MaskOverlay(all["Q4"], all["W50"])
	check(err)
	write("W50.ffn", overlay)
	fmt.Printf("shared %d bytes of W50, distinct FFN %d bytes\n", len(all["W50"])-len(overlay), len(overlay))
}
