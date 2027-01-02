package chat

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const priorDir = "experiments/2027-01-02-nuc-qwen4-opencode-go"
const guideFixture = "experiments/2027-01-02-nuc-qwen4-fmatrix/guide.txt"

var questions = map[string][2]string{
	"rises": {
		"ツールは使わず、整数列 values の隣り合う要素で直前より値が増えた回数を返す count_rises(values) をPythonで書いて。ループを使い、コードのみ。説明、Markdown、テストは不要。",
		"同じ処理をGoの countRises(values []int) int に書き換えて。コードのみ。パッケージ宣言、説明、Markdown、ツールは不要。",
	},
	"sign": {
		"Without tools, write count_sign_changes(values) in Python to count adjacent pairs of integers with opposite signs. Ignore pairs with a zero. Use a loop. Only plain code, no markdown, tests or explanation.",
		"Rewrite it in Go as countSignChanges(values []int) int. Only plain code, no package, markdown, tools or explanation.",
	},

	"triples": {"Without tools, write sum_of_triples(values) in Python to return the sum of the integers divisible by three. Use a loop. Only code, no tests, no markdown or explanation.", ""},
}

type controlTurn struct {
	Inputs, Outputs int
	InputSHA        string `json:"input_sha"`
	TopSHA          string `json:"top2_sha"`
}
type benchKey struct {
	task    string
	padding int
}
type benchInput struct {
	ids []int
	end int
	sha string
}
type fixtures struct {
	root    string
	vocab   *q4.Vocab
	tools   schema
	prev    map[string][2]controlTurn
	input   map[benchKey]benchInput
	observe func(*q4.Result)
}

func benchRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv("NUC_BENCH_ROOT")
	if root == "" {
		t.Skip("set NUC_BENCH_ROOT to the repository root to opt in")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("require absolute repository root")
	}
	return root
}
func benchOutput(t *testing.T) *os.File {
	t.Helper()
	path := os.Getenv("NUC_BENCH_OUTPUT")
	if !filepath.IsAbs(path) {
		t.Fatal("set NUC_BENCH_OUTPUT to a new absolute path")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := f.Close(); e != nil {
			t.Error(e)
		}
	})
	return f
}

func hashIDs(ids []int) string {
	var raw []byte
	for _, id := range ids {
		raw = binary.LittleEndian.AppendUint32(raw, uint32(id))
	}
	return q4.Digest(raw)
}
func hashTop(predictions []q4.Prediction) string {
	var raw []byte
	for _, p := range predictions {
		for _, x := range [...]uint32{uint32(p.ID), uint32(p.Second), p.Score, p.RunnerUp} {
			raw = binary.LittleEndian.AppendUint32(raw, x)
		}
	}
	return q4.Digest(raw)
}

// Recover only the public, compact schema. Verify the actual formatter and
// tokenizer reproduce the input sent by OpenCode before connecting to a board.
func publicSchema(t *testing.T, root string) schema {
	t.Helper()
	g, err := os.ReadFile(filepath.Join(root, guideFixture))
	if err != nil {
		t.Fatal(err)
	}
	var s schema
	for _, l := range strings.Split(string(g), "\n") {
		name, rest, ok := strings.Cut(l, "(")
		if !ok || !validName.MatchString(name) {
			continue
		}
		fields, desc, ok := strings.Cut(rest, ")")
		if !ok {
			t.Fatal("malformed declaration")
		}
		x := tool{name: name, desc: strings.TrimSpace(desc), props: &object{fields: map[string]any{}}}
		for _, field := range strings.Split(fields, ",") {
			k, kind, ok := strings.Cut(field, ":")
			if !ok {
				t.Fatal("malformed field")
			}
			k, optional := strings.CutSuffix(k, "?")
			if !optional {
				x.required = append(x.required, k)
			}
			x.props.set(k, &object{fields: map[string]any{"type": kind}})
		}
		s.tools = append(s.tools, x)
	}
	if len(s.tools) != 7 || s.prompt(true, true) != string(g) || s.writeKey() != "path" {
		t.Fatal("schema fixture changed")
	}
	return s
}

func benchFixtures(t *testing.T) *fixtures {
	t.Helper()
	root := benchRoot(t)
	v, err := q4.OpenVocab(root, true)
	if err != nil {
		t.Fatal(err)
	}
	suffix, err := v.Suffix()
	if err != nil {
		t.Fatal(err)
	}
	f := &fixtures{root: root, vocab: v, tools: publicSchema(t, root), prev: make(map[string][2]controlTurn), input: make(map[benchKey]benchInput)}
	file, err := os.Open(filepath.Join(root, priorDir, "board.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	counts := map[string]int{}
	for sc.Scan() {
		var run struct {
			Trial struct{ Mode, Task, Version string }
			Turns [2]controlTurn
		}
		if err := json.Unmarshal(sc.Bytes(), &run); err != nil {
			t.Fatal(err)
		}
		if run.Trial.Mode != "agent" || run.Trial.Version != "go" {
			continue
		}
		task := run.Trial.Task
		if prev, ok := f.prev[task]; ok && prev != run.Turns {
			t.Fatal("unstable reference", task)
		}
		f.prev[task] = run.Turns
		counts[task]++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if counts["rises"] != 4 || counts["sign"] != 4 {
		t.Fatal("missing Go/agent controls", counts)
	}
	for _, k := range []benchKey{{"rises", 0}, {"sign", 0}, {"triples", 0}, {"triples", 128}, {"triples", 512}} {
		msg := strings.Repeat("pad ", k.padding) + questions[k.task][0]
		c := completion{guide: f.tools.prompt(true, true), turns: []turn{{"user", msg}}, limit: 1024}
		if err := c.encode(q4.CurrentLimits, v.Encode); err != nil {
			t.Fatal(err)
		}
		x := benchInput{ids: c.ids, end: bodyEnd(c.ids, suffix), sha: hashIDs(c.ids)}
		if !q4.PublicGuide(x.ids, x.end) || c.limit != 1024 {
			t.Fatal("public guide or limit changed", k, c.limit, x.end)
		}
		if ref, ok := f.prev[k.task]; ok && (x.sha != ref[0].InputSHA || len(x.ids) != ref[0].Inputs) {
			t.Fatal("input mismatch", k, len(x.ids), x.sha, ref[0].Inputs)
		}
		if k.padding > 0 && len(x.ids)-len(f.input[benchKey{k.task, 0}].ids) != k.padding {
			t.Fatal("padding mismatch", k, len(x.ids))
		}
		f.input[k] = x
		t.Logf("checked %s +%d: %d input IDs, %d uncached", k.task, k.padding, len(x.ids), len(x.ids)-q4.GuidePos)
	}
	return f
}
func TestBottleneckFixture(t *testing.T) { benchFixtures(t) }
