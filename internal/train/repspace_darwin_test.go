//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

const spaceBuild = "build/state-space/"
const spaceDir = "experiments/2026-12-21-state-space/"

// Indices 0–127 are Wiki. Indices 128–255 are Book.
// These cases were selected on observed seed 42 outcomes, never as a test.
var spaceCases = []int{77, 2, 9, 36, 32, 128 + 26, 128 + 2, 107, 0, 7, 1, 128}

const spaceSteps = 48

type spaceChoice struct {
	Top         [3]int
	P           [3]float64
	Actual      int
	Probability float64
	Rank        int
}

func spaceChoiceFor(y []float32, id int) spaceChoice {
	out := spaceChoice{Actual: id, Rank: 1, Top: [3]int{-1, -1, -1}}
	for i, x := range y {
		if x > y[id] || x == y[id] && i < id {
			out.Rank++
		}
		for j, prev := range out.Top {
			if prev < 0 || x > y[prev] {
				copy(out.Top[j+1:], out.Top[j:2])
				out.Top[j] = i
				break
			}
		}
	}
	out.Probability = math.Exp2(-namesLoss(y, id))
	for j, i := range out.Top {
		out.P[j] = out.Probability * math.Exp(float64(y[i])-float64(y[id]))
	}
	return out
}

type spaceCase struct {
	ID         int
	Prompt     string
	Text       [3]string
	Repeat     onPoint
	Projection spaceProjection
	Choices    []spaceChoice
}
type spaceContext struct {
	Source      string
	Row, Offset int
	Prefix      string
	Choice      spaceChoice
	So          float64
}
type spaceCloud struct {
	Word       string
	Samples    []spaceContext
	Projection spaceProjection
	rows       [][]float32
}
type spaceFile struct {
	Model, Alphabet, SHA string
	Params               int
	Embedding            spaceProjection
	Cases                []spaceCase
	Clouds               []spaceCloud
}
type spaceTrace struct {
	H       [3][spaceSteps + 1][]float32 // h[0] follows the prompt. h[48] follows all 48 continuations.
	Text    [3][]rune
	Example spaceCase
	Hits    [2][]spaceContext
	States  [2][][]float32
}

func spaceReadout(m *model, h []float32) []float32 {
	return (&tape{eval: true}).linear(m.emb, vec{x: h}).x[256:]
}
func spaceDescribe(m *model, c pixelCodec, src string, i, start int, seq []symbol, h []float32) spaceContext {
	end := start + 4
	y := spaceReadout(m, h)
	return spaceContext{src, i, start, pgText(c, seq[max(0, end-16):end]), spaceChoiceFor(y, seq[end][0]-256), math.Exp2(-namesLoss(y, c.ids['そ']-256))}
}

// Replay each path without access to future tokens. A lookup with h[k]
// scores the (k+1)st character, including h[0] shared by the three paths.
func spaceRecord(m *model, c pixelCodec, rows [2][][]symbol, raw, hashes [][]string, i int, atlas bool) *spaceTrace {
	doc, row := i/128, i%128
	s := &spaceTrace{}
	a := &s.Example
	a.ID = i
	a.Prompt = pgText(c, rows[doc][row][:16])
	a.Text[0] = pgText(c, rows[doc][row][16:64])
	var flat [][]float32
	record := atlas && slices.Contains(spaceCases, i)
	for j := range 3 {
		mode, seed, slot := "original", 0, 0
		if j != 0 {
			rec := raw[2*i+j-1]
			mode, seed, slot = pgSelectors[j-1].name, 1101+2000*doc+row, 2*j-1
			if rec[0] != pgDocs[doc] || qInt(rec[1]) != row || rec[2] != mode || qInt(rec[3]) != seed || rec[4] != a.Prompt {
				panic("inconsistent prompt")
			}
			a.Text[j] = string([]rune(rec[5])[:spaceSteps])
		}
		ck := hashes[i*5+slot]
		if ck[0] != pgDocs[doc] || qInt(ck[1]) != row || ck[2] != mode || qInt(ck[3]) != seed || qInt(ck[4]) != spaceSteps || ck[9] != fmt.Sprintf("%x", sha256.Sum256([]byte(a.Text[j]))) {
			panic("generation digest")
		}
		s.Text[j] = []rune(a.Text[j])
		seq := c.encode(a.Prompt + a.Text[j])
		if len(seq) != 64 || slices.ContainsFunc(seq, func(v symbol) bool { return v[0] < 256 }) {
			panic("invalid replay")
		}
		d := decoder(m, c)
		var sampler sampleState
		sampler.start(uint32(seed))
		for _, z := range seq[:15] {
			d.push(z)
		}
		for k := 0; k <= spaceSteps; k++ {
			h := d.push(seq[15+k]).x
			if len(h) != 96 {
				panic("wrong dimension")
			}
			s.H[j][k] = h
			if k == spaceSteps {
				break
			}
			if !record && j == 0 {
				continue
			}
			y := spaceReadout(m, h)
			actual := seq[k+16][0] - 256
			if record {
				a.Choices = append(a.Choices, spaceChoiceFor(y, actual))
				flat = append(flat, h)
			}
			if j != 0 && sampler.pick(y, pgSelectors[j-1], false) != actual {
				panic("sampling replay differs")
			}
		}
		if !slices.Equal(s.H[j][0], s.H[0][0]) {
			panic("three paths disagree at prompt")
		}
		if atlas && j == 1 {
			for idx, w := range phraseList[:2] {
				word := []rune(w)
				if len(word) != 4 {
					panic("expected four characters")
				}
				for k := 0; k+4 < spaceSteps; k++ {
					if slices.Equal(s.Text[j][k:k+4], word) {
						h := s.H[j][k+4]
						info := spaceDescribe(m, c, pgDocs[doc]+"-greedy", row, k+16, seq, h)
						s.Hits[idx] = append(s.Hits[idx], info)
						s.States[idx] = append(s.States[idx], h)
					}
				}
			}
		}
	}
	a.Repeat = onFirst(s.Text[1])
	if record {
		a.Projection = spaceProject(flat)
	}
	return s
}

func spaceBase(m *model, c pixelCodec, name, sha string) spaceFile {
	a := spaceFile{Model: name, SHA: sha, Params: m.count(), Alphabet: c.Alphabet}
	if c.Mode != "A" || m.d != 96 || len(m.emb.x) != (256+len(c.letters))*m.d {
		panic("unexpected readout")
	}
	var w [][]float32
	for j := range c.letters {
		i := (256 + j) * m.d
		w = append(w, m.emb.x[i:i+m.d])
	}
	a.Embedding = spaceProject(w)
	return a
}

func spaceSave(a spaceFile, path string) {
	b, e := json.Marshal(a)
	mustWiki(e)
	mustWiki(os.WriteFile(path+".tmp", b, 0644))
	mustWiki(os.Rename(path+".tmp", path))
	fmt.Printf("wrote %s %d bytes, %d characters, %d examples\n", path, len(b), len(a.Embedding.XYZ), len(a.Cases))
}

func spaceSetup(t *testing.T, key string) []string {
	value := os.Getenv(key)
	if value == "" {
		t.Skip(key + "=Target-42 or a comma-separated list")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(spaceBuild, 0755))
	var names []string
	for _, name := range strings.Split(value, ",") {
		ok := false
		for _, s := range pgSeeds {
			for _, a := range onArms {
				if name == pgName(a, s) {
					ok = true
				}
			}
		}
		if !ok || slices.Contains(names, name) {
			t.Fatal("bad model list", value)
		}
		names = append(names, name)
	}
	return names
}
func TestRepSpaceQuick(t *testing.T) {
	for _, name := range spaceSetup(t, "SPACE_QUICK") {
		m, c, l := pgChecked(t, name)
		rows := pgRead(t, c, "test")
		raw := pgCSV(t, pgRoot+name+"-local.csv", 6)
		hashes := pgCSV(t, pgRoot+name+"-cycles.csv", 10)
		a := spaceBase(m, c, name, l.WeightHash)
		for _, i := range spaceCases {
			a.Cases = append(a.Cases, spaceRecord(m, c, rows, raw, hashes, i, true).Example)
		}
		spaceSave(a, spaceBuild+name+"-quick.json")
	}
}

func TestRepSpacePage(t *testing.T) {
	names := spaceSetup(t, "SPACE_PAGE")
	page, e := os.ReadFile("internal/train/testdata/repspace.html")
	mustWiki(e)
	const marker = "<!--SPACE_INPUT-->"
	if bytes.Count(page, []byte(marker)) != 1 {
		t.Fatal("missing data placeholder")
	}
	var content bytes.Buffer
	for _, name := range names {
		ext := ".json"
		if os.Getenv("SPACE_PREVIEW") == "1" {
			ext = "-quick.json"
		}
		b, e := os.ReadFile(spaceBuild + name + ext)
		mustWiki(e)
		var a spaceFile
		mustWiki(json.Unmarshal(b, &a))
		if a.Model != name || len(a.Cases) != len(spaceCases) || a.SHA != pgHash(t, pgRoot+name+".safetensors") || bytes.Contains(b, []byte("<")) {
			t.Fatal("unsafe data", name)
		}
		if ext == ".json" && len(a.Clouds) != 2 {
			t.Fatal("incomplete data", name)
		}
		fmt.Fprintf(&content, "<script type=\"application/json\" data-source=\"%s\">", name)
		content.Write(b)
		content.WriteString("</script>\n")
	}
	page = bytes.Replace(page, []byte(marker), content.Bytes(), 1)
	mustWiki(os.WriteFile(spaceBuild+"index.tmp", page, 0644))
	mustWiki(os.Rename(spaceBuild+"index.tmp", spaceBuild+"index.html"))
	fmt.Println("standalone page", names, len(page))
}
