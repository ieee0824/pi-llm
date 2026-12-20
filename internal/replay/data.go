// Package replay verifies the original experiment records before producing reports.
// No training code or device connection is required.
package replay

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type row map[string]string
type record struct {
	Experiment, Metric, Condition, Model, Seed string
	Hits, Total                                int
	Value                                      float64
	Source                                     string
}
type sample struct{ Experiment, Condition, Model, Seed, Prompt, Gold, Pred string }
type report struct {
	Records []record
	Samples []sample
	raw     map[string]json.RawMessage
	counts  map[[3]string]int
}

const snapshot = "ja/replay/observations.json.gz"
const (
	rescored = "再採点"
	saved    = "記録値"
	replayed = "再実行"
)

type failure struct{ error }

func check(e error) {
	if e != nil {
		panic(failure{e})
	}
}
func require(ok bool, msg string, a ...any) {
	if !ok {
		check(fmt.Errorf(msg, a...))
	}
}
func guard(err *error) {
	if p := recover(); p != nil {
		f, ok := p.(failure)
		if !ok {
			panic(p)
		}
		*err = f.error
	}
}
func read(path string) []byte   { b, e := os.ReadFile(path); check(e); return b }
func decode[T any](b []byte) T  { var x T; check(json.Unmarshal(b, &x)); return x }
func file[T any](path string) T { return decode[T](read(path)) }
func lines[T any](path string) []T {
	var rows []T
	s := bufio.NewScanner(bytes.NewReader(read(path)))
	for s.Scan() {
		rows = append(rows, decode[T](s.Bytes()))
	}
	check(s.Err())
	return rows
}
func table(path string, n int) []row {
	data, e := csv.NewReader(bytes.NewReader(read("ja/" + path + ".csv"))).ReadAll()
	check(e)
	require(len(data) == n+1, "%s: expected %d rows, got %d", path, n, len(data)-1)
	var rows []row
	for _, a := range data[1:] {
		r := row{}
		for j, k := range data[0] {
			r[k] = a[j]
		}
		rows = append(rows, r)
	}
	return rows
}
func (r row) i(k string) int { v, e := strconv.Atoi(r[k]); check(e); return v }
func (r row) f(k string) float64 {
	v, e := strconv.ParseFloat(r[k], 64)
	check(e)
	require(!math.IsNaN(v) && !math.IsInf(v, 0), "bad %s", k)
	return v
}
func (r row) verify(k string, v float64) {
	require(math.Abs(r.f(k)-v) < 1e-7, "%s: %s expected %s, got %v", r, k, r[k], v)
}
func (r row) eq(k string, v int) { require(r.i(k) == v, "%v: %s expected %s, got %d", r, k, r[k], v) }
func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}
func (p *report) add(exp, metric, cond, model, seed string, h, n int, src string) {
	require(n > 0 && h >= 0 && h <= n, "%s %s: %d/%d", exp, cond, h, n)
	p.Records = append(p.Records, record{exp, metric, cond, model, seed, h, n, 100 * float64(h) / float64(n), src})
}
func (p *report) value(exp, metric, cond, model, seed string, v float64, src string) {
	p.Records = append(p.Records, record{exp, metric, cond, model, seed, 0, 0, v, src})
}
func (p *report) example(s sample) {
	key := [3]string{s.Experiment, s.Condition, s.Model}
	if s.Gold != s.Pred {
		key[2] += "!"
	}
	if p.counts[key] < 2 {
		p.Samples = append(p.Samples, s)
		p.counts[key]++
	}
}
func obs[T any](p *report, key string) T {
	b, ok := p.raw[key]
	require(ok, "missing observations: %s", key)
	return decode[T](b)
}

var splits = []string{"train", "dev", "pair", "color", "both"}

type prediction struct {
	Predictions []int   `json:"predictions"`
	Steps       [][]int `json:"generated_steps,omitempty"`
}

func runKey(r row, identity bool) string {
	if identity && r["mode"] != "base" {
		return "identity/" + r["mode"] + "/" + r["model"] + "_" + r["seed"]
	}
	if identity {
		return "relations/refine5/" + r["model"] + "_8_" + r["seed"]
	}
	return "relations/" + r["schedule"] + "/" + r["model"] + "_" + r["width"] + "_" + r["seed"]
}

// Pack selects only public experiment predictions, never prompts, checkpoints or training logs.
func Pack() (err error) {
	defer guard(&err)
	data := map[string]any{}
	for _, id := range []bool{false, true} {
		rows := table("relations/results", 250)
		if id {
			rows = table("identity/results", 42)
		}
		for _, r := range rows {
			key := runKey(r, id)
			if _, ok := data[key]; ok {
				continue
			}
			d := file[map[string]json.RawMessage]("build/" + key + ".json")
			m := map[string]prediction{}
			for _, s := range splits {
				m[s] = decode[prediction](d[s])
			}
			data[key] = m
		}
	}
	for _, name := range []string{"2gram", "4gram", "8gram", "transformer", "wm", "merged"} {
		key := "context/" + name
		scores := file[map[string]json.RawMessage]("build/" + key + ".json")
		if !strings.HasSuffix(name, "gram") {
			for k, v := range file[map[string]json.RawMessage]("build/" + key + "_long.json") {
				scores[k] = v
			}
		}
		require(len(scores) == 26, "context: %s", name)
		for k, b := range scores {
			var v any
			check(json.Unmarshal(b, &v))
			items, valid := v.([]any)
			require(valid, "invalid context %s", k)
			for _, x := range items {
				switch u := x.(type) {
				case float64:
				case []any:
					require(len(u) == 2, "bad context pair")
					_, ok := u[0].(float64)
					require(ok, "expected loss")
					switch u[1].(type) {
					case bool, float64:
					default:
						check(fmt.Errorf("bad hit"))
					}
				default:
					check(fmt.Errorf("unexpected context %s", k))
				}
			}
		}
		data[key] = scores
	}
	for _, s := range []string{"41", "42", "43"} {
		key := "recurrent/result_" + s
		data[key] = file[map[string][]int]("build/" + key + ".json")
		for _, tag := range []string{"tf", "wm"} {
			k := "multi/direct_" + tag + "_" + s
			data[k] = file[map[string][]int]("build/" + k + ".json")
			k = "multi/trace_" + tag + "_" + s
			data[k] = file[[][]int]("build/" + k + ".json")
		}
	}
	for _, name := range []string{"hundred", "merged"} {
		key := name + "/paired"
		var pairs [][2]float64
		for i, l := range strings.Split(string(read("build/"+key+".log")), "\n") {
			if i == 128 {
				require(strings.HasPrefix(l, "total "), "missing total")
				break
			}
			var idx, h int
			var loss float64
			_, e := fmt.Sscan(l, &idx, &h, &loss)
			check(e)
			require(idx == i+1 && h >= 0 && h <= 63, "bad window")
			pairs = append(pairs, [2]float64{float64(h), loss})
		}
		data[key] = pairs
	}
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	check(json.NewEncoder(gz).Encode(data))
	check(gz.Close())
	check(os.MkdirAll(filepath.Dir(snapshot), 0755))
	check(os.WriteFile(snapshot, b.Bytes(), 0644))
	return nil
}

func loadReport() *report {
	gz, e := gzip.NewReader(bytes.NewReader(read(snapshot)))
	check(e)
	defer gz.Close()
	b, e := io.ReadAll(gz)
	check(e)
	return &report{raw: decode[map[string]json.RawMessage](b), counts: map[[3]string]int{}}
}
