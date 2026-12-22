//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Local reader only. No training excerpts, weights, or generated
// completions are embedded into the repository or sent to a server.
//
//go:embed testdata/repinspect.html
var riPage []byte

const riRoot = "build/repetition-learning/"

func TestRepetitionPrompt(t *testing.T) {
	prompt := os.Getenv("REP_PROMPT")
	if prompt == "" {
		t.Skip("set REP_PROMPT for local greedy comparison")
	}
	if !utf8.ValidString(prompt) {
		t.Fatal("use UTF-8")
	}
	t.Chdir("../..")
	key := os.Getenv("REP_SEED")
	if key == "" {
		key = "42"
	}
	seeds := ulSeed(key)
	arms := slices.Clone(ulArms)
	if env := os.Getenv("REP_ARMS"); env != "" {
		arms = strings.Split(env, ",")
	}
	fmt.Println("入力", prompt)
	for _, s := range seeds {
		for _, a := range arms {
			k := pgName(a, s)
			var file string
			switch {
			case a == "Base":
				file = pgRoot + pgName("Target", s)
			case slices.Contains(ulArms, a):
				file = ulRoot + k
			case a == "Role" || a == "Joint":
				file = crRoot + k
			case slices.Contains(rsNew, a):
				file = rsRoot + k
			case a == "Write" || a == "Point":
				file = apRoot + k
			case a == "Again" || a == "New":
				file = mpRoot + k
			default:
				t.Fatal("unknown arm", a)
			}
			m, c, e := loadPixel(file)
			mustWiki(e)
			if m.count() != 999492 || c.Mode != "A" || c.Loop != "W2" || c.QueryLoRA != queryValue {
				t.Fatal("wrong model", k)
			}
			line := pgSelectors[0].generate(m, c, prompt, 1101, ulLength)
			v := []rune(line)
			fmt.Printf("[%s] %s\n  反復の周期 %d字、重複4字 %d/45\n", k, line, onFirst(v).Period, pgDuplicates(v, 4))
		}
	}
}

type riSentence struct {
	Text                           string
	Start, Period, End, Dup4, Hits int
	Bits                           float64
	Pieces                         [][4]int `json:",omitempty"`
	Phrases                        [][3]int
}
type riSet struct {
	ID      string
	Arms    []string
	Prompts []string
	Trials  map[int]map[string][]riSentence
}
type riScene struct {
	Topic, Kind      string
	Prompts, Answers [4]string
}
type riDocument struct {
	Cache   map[string]map[int][6]ncMix        `json:",omitempty"`
	Copy    map[int]map[string][][4][3]float64 `json:",omitempty"`
	Seeds   []int
	Panels  []riSet
	Scenes  []riScene
	Replies map[int]map[string][][4]string
	Focus   map[int]map[string][][4][][2]float64
}

func riCollect(t *testing.T, part string, arms []string, seeds []int) riSet {
	panel := riSet{part, arms, make([]string, 256), map[int]map[string][]riSentence{}}
	var gold []string
	path := ulRoot + part + ".jsonl"
	if part == "fresh" {
		path = rsRoot + "fresh.jsonl"
	} else if part == "natural" {
		path = apRoot + "natural.jsonl"
	}
	read := func(v namesExcerpt) { gold = append(gold, v.Text) }
	more, extra := strings.CutPrefix(part, "prose-")
	if extra {
		for _, d := range pgDocs {
			rnRead(mpRoot+d+"-"+more+".jsonl", read)
		}
	} else {
		rnRead(path, read)
	}
	if len(gold) != 256 {
		t.Fatal("input file")
	}
	for _, s := range seeds {
		trial := map[string][]riSentence{}
		for _, arm := range arms {
			key := pgName(arm, s)
			var rows [][]string
			var check []ulCase
			if part == "fresh" {
				check = rsRead(t, rsRoot, key).Cases
				rows = pgCSV(t, rsRoot+key+"-local.csv", 5)
			} else if part == "natural" {
				check = mpReadScores(t, apRoot, key, "natural", apManifest).Cases
				rows = pgCSV(t, apRoot+key+"-natural-local.csv", 5)
			} else if extra {
				check = mpReadEval(t, mpRoot, key, more).Cases
				rows = pgCSV(t, mpRoot+key+"-"+more+"-local.csv", 5)
			} else {
				check = ulParse(t, ulRoot, key+"-"+part).Cases
				rows = pgCSV(t, ulRoot+key+"-"+part+"-local.csv", 4)
			}
			if len(rows) != 256 {
				t.Fatal(key, part, len(rows))
			}
			for i, r := range rows {
				v := check[i]
				phrase, prefix := []rune(r[3]), r[2]
				if len(phrase) != 48 || len([]rune(prefix)) != 16 || r[0] != pgDocs[i/128] || qInt(r[1]) != i%128 ||
					ulDigest(gold[i]) != v.Window || !strings.HasPrefix(gold[i], prefix) || ulDigest(r[3]) != v.Output ||
					v.Event != onFirst(phrase) || v.Dup4 != pgDuplicates(phrase, 4) || v.Full.N != 64 || !finite(v.Full.Bits) {
					t.Fatal("local output did not reproduce calculation", key, i)
				}
				if panel.Prompts[i] != "" && panel.Prompts[i] != prefix {
					t.Fatal("unpaired input", key, i)
				}
				panel.Prompts[i] = prefix
				p := v.Event
				trial[arm] = append(trial[arm], riSentence{Text: r[3], Start: p.Start, Period: p.Period, End: p.Finish + p.Extra, Dup4: v.Dup4, Hits: v.Full.Hits, Bits: math.Round(v.Full.Bits*1e7) / 1e7})
			}
		}
		panel.Trials[s] = trial
	}
	return panel
}

func riAnswers(t *testing.T, v *riDocument, arms []string) {
	position := slices.Contains(arms, "Point")
	part, root := "test", crRoot
	if position {
		part, root = "reserve", apRoot
		v.Focus = map[int]map[string][][4][][2]float64{}
	}
	h := crMaterial(part)
	for _, q := range h {
		x := riScene{Topic: q.Topic, Kind: q.Kind}
		for k := range 4 {
			x.Prompts[k] = q.prompt(k)
			x.Answers[k] = q.answer(k) + namesStop
		}
		v.Scenes = append(v.Scenes, x)
	}
	v.Replies = map[int]map[string][][4]string{}
	for _, s := range v.Seeds {
		trial := map[string][][4]string{}
		if position {
			v.Focus[s] = map[string][][4][][2]float64{}
		}
		for _, a := range arms {
			key := pgName(a, s)
			raw := pgCSV(t, root+key+"-"+part+"-local.csv", 7)
			answers := crReadEval(t, root, key, part)
			if position {
				p := apAnswers(t, root, key)
				natural := mpReadScores(t, apRoot, key, "natural", apManifest)
				if natural.Weight != p.Weight || answers.Weight != p.Weight {
					t.Fatal("model identifier")
				}
				stat := make([][4][][2]float64, len(h))
				for i, g := range p.Focus {
					for k, chars := range g {
						for _, x := range chars {
							if x.Count == 1 {
								stat[i][k] = append(stat[i][k], [2]float64{float64(x.Correct), math.Round(x.Probability*1e7) / 1e7})
							}
						}
					}
				}
				v.Focus[s][a] = stat
			}
			if len(raw) != 4*len(h) {
				t.Fatal("missing questions")
			}
			rows := make([][4]string, len(h))
			for j, row := range raw {
				i, k := j/4, j%4
				r := answers.Results[i][k]
				q := h[i]
				if qInt(row[2]) != i || qInt(row[3]) != k || row[4] != q.prompt(k) || row[5] != q.answer(k)+namesStop || row[0] != q.Kind || row[1] != q.Topic || crAnswerFor(q.answer(k), q.foil(k), row[6], r.Bits, r.Alt) != r {
					t.Fatal("mismatched answer", key, i, k)
				}
				rows[i][k] = row[6]
			}
			trial[a] = rows
		}
		v.Replies[s] = trial
	}
}
func riLong(t *testing.T, seeds []int) riSet {
	panel := riSet{"long", ulArms, make([]string, 0, 256), map[int]map[string][]riSentence{}}
	if pgHash(t, lrRoot+"openings.jsonl") != lrInput {
		t.Fatal("inputs")
	}
	rnRead(lrRoot+"openings.jsonl", func(v namesExcerpt) { panel.Prompts = append(panel.Prompts, string([]rune(v.Text)[:16])) })
	if len(panel.Prompts) != 256 {
		t.Fatal("openings")
	}
	tri := rsIndex(t)
	for _, s := range seeds {
		trial := map[string][]riSentence{}
		for _, a := range ulArms {
			name := pgName(a, s)
			rec := lrGet(t, lrRoot, name)
			rows := pgCSV(t, lrRoot+name+"-local.csv", 4)
			if len(rows) != 256 || rec.Trigrams != len(tri) {
				t.Fatal("output")
			}
			for i, r := range rows {
				z := rec.Rows[i]
				if r[0] != pgDocs[i/128] || qInt(r[1]) != i%128 || r[2] != panel.Prompts[i] || lrInspect(tri, r[2], r[3]) != z {
					t.Fatal("mismatch", name, i)
				}
				v := riSentence{Text: r[3], Period: z.First.Period}
				for j, iv := range lrIntervals {
					x := onFirst([]rune(v.Text)[iv[0]:iv[1]])
					v.Pieces = append(v.Pieces, [4]int{x.Start, x.Period, x.Finish + x.Extra, z.Parts[j].Dup4})
				}
				trial[a] = append(trial[a], v)
			}
		}
		panel.Trials[s] = trial
	}
	return panel
}

func TestRepetitionReader(t *testing.T) {
	k := os.Getenv("REP_REPORT")
	if k == "" {
		t.Skip("REP_REPORT=all")
	}
	t.Chdir("../..")
	v := riDocument{Seeds: pgSeeds}
	name := "compare.html"
	if k == "cache" || k == "cache-preview" {
		name = "cache.html"
		if k == "cache-preview" {
			name = "cache-preview.html"
		}
	} else if k == "long" || k == "long-preview" {
		name = "long.html"
		if k == "long-preview" {
			name = "long-preview.html"
			v.Seeds = []int{42}
		}
	} else if k == "recombination" || k == "copy-preview" {
		name = "recombination.html"
		if k == "copy-preview" {
			v.Seeds = []int{42}
			name = "copy-preview.html"
		}
	} else if k == "story" || k == "story-preview" {
		name = "story.html"
		if k == "story-preview" {
			v.Seeds = []int{42}
			name = "story-preview.html"
		}
	} else if k == "position" {
		name = "position.html"
	} else if k == "preview" {
		v.Seeds = []int{42}
		name = "preview.html"
	} else if k == "ul" {
		name = "first-comparison.html"
	} else if k != "all" && k != "prose" {
		t.Fatal("mode")
	}
	if k == "cache" || k == "cache-preview" {
		riCache(t, &v, k == "cache-preview")
	} else if k == "long" || k == "long-preview" {
		v.Panels = append(v.Panels, riLong(t, v.Seeds))
	} else if k == "recombination" || k == "copy-preview" {
		riRecombination(t, &v, k == "copy-preview")
	} else if k == "story" || k == "story-preview" {
		riStories(t, &v)
	} else if k == "position" {
		v.Panels = append(v.Panels, riCollect(t, "natural", apArms, v.Seeds))
		riAnswers(t, &v, apArms)
	} else {
		v.Panels = append(v.Panels, riCollect(t, "test", ulArms, v.Seeds))
	}
	if k == "all" || k == "prose" {
		v.Panels = append(v.Panels, riCollect(t, "reserve", append(slices.Clone(ulArms), "Role", "Joint"), v.Seeds), riCollect(t, "fresh", append(slices.Clone(ulArms), rsNew...), v.Seeds))
		riAnswers(t, &v, crArms)
		if k == "prose" {
			for _, part := range []string{"prose-test", "prose-reserve"} {
				v.Panels = append(v.Panels, riCollect(t, part, mpArms, v.Seeds))
			}
		}
	} else if k == "preview" {
		v.Panels = append(v.Panels, riCollect(t, "reserve", ulArms, v.Seeds))
		riAnswers(t, &v, crArms[:3])
	}
	phrases := riPhrases(t, &v)
	data, e := json.Marshal(v)
	mustWiki(e)
	if bytes.Count(riPage, []byte("__DATA__")) != 1 || bytes.Contains(data, []byte("<")) {
		t.Fatal("unsafe data embedding")
	}
	blob := bytes.Replace(riPage, []byte("__DATA__"), data, 1)
	mustWiki(os.WriteFile(riRoot+name, blob, 0600))
	mustWiki(os.WriteFile(riRoot+strings.TrimSuffix(name, ".html")+"-phrases.csv", phrases, 0600))
	fmt.Println(riRoot+name, len(blob), "bytes", len(v.Seeds), "seeds", len(v.Panels), "natural sets", len(v.Scenes), "scenes")
}

// Join the two readouts for each frozen set of weights. All answer
// and repetition flags are recalculated from the local text.
func riRecombination(t *testing.T, v *riDocument, preview bool) {
	groups := cxGroups()
	cxInputs(t)
	for _, g := range groups {
		x := riScene{Topic: g.Topic, Kind: g.Kind}
		for j := range 4 {
			x.Prompts[j] = g.prompt(j)
			x.Answers[j] = g.answer(j) + namesStop
		}
		v.Scenes = append(v.Scenes, x)
	}
	arms, sources := cxArms, cxSources
	if preview {
		arms = arms[:2]
		sources = sources[:1]
	}
	p := riSet{ID: "recombination", Arms: arms, Trials: map[int]map[string][]riSentence{}}
	rnRead(cxRoot+"natural.jsonl", func(x namesExcerpt) { p.Prompts = append(p.Prompts, string([]rune(x.Text)[:16])) })
	v.Replies = map[int]map[string][][4]string{}
	v.Focus = map[int]map[string][][4][][2]float64{}
	v.Copy = map[int]map[string][][4][3]float64{}
	for _, seed := range v.Seeds {
		v.Replies[seed] = map[string][][4]string{}
		v.Focus[seed] = map[string][][4][][2]float64{}
		v.Copy[seed] = map[string][][4][3]float64{}
		p.Trials[seed] = map[string][]riSentence{}
		for _, arm := range sources {
			r := cxLoadEval(t, cxRoot, arm, seed)
			prefix := cxRoot + pgName(arm, seed)
			raw := pgCSV(t, prefix+"-answers-local.csv", 8)
			local := pgCSV(t, prefix+"-local.csv", 5)
			if len(raw) != 4*len(groups) || len(local) != len(p.Prompts) {
				t.Fatal("recombination lengths")
			}
			for a, method := range []string{arm, cxWith(arm)} {
				for i, h := range groups {
					var answer [4]string
					var f [4][][2]float64
					var gate [4][3]float64
					for k := range 4 {
						q := raw[i*4+k]
						z := r.Answer[i][k]
						if q[0] != h.Kind || q[1] != h.Topic || qInt(q[2]) != i || qInt(q[3]) != k || q[4] != h.prompt(k) || q[5] != h.answer(k)+namesStop {
							t.Fatal("scene", i, k)
						}
						answer[k] = q[6+a]
						score := crAnswerFor(h.answer(k), h.foil(k), answer[k], 0, 0)
						if z.Exact>>a&1 != qBool(score.Exact) || z.First>>a&1 != qBool(score.First) || z.Listed>>a&1 != qBool(score.Listed) || z.Name>>a&1 != qBool(score.Name) {
							t.Fatal("recombined answer", i, k)
						}
						for j, x := range z.Focus {
							f[k] = append(f[k], [2]float64{float64(z.Position[j]), math.Round(x*1e6) / 1e6})
						}
						for j, x := range z.Borrow {
							gate[k][j] = math.Round(x*1e6) / 1e6
						}
					}
					v.Focus[seed][method] = append(v.Focus[seed][method], f)
					v.Replies[seed][method] = append(v.Replies[seed][method], answer)
					if a == 1 {
						v.Copy[seed][method] = append(v.Copy[seed][method], gate)
					}
				}
				for i, row := range local {
					s := row[3+a]
					letters := []rune(s)
					e := onFirst(letters)
					x := r.Prose[i][a]
					if len(letters) != 48 || row[0] != pgDocs[i/128] || qInt(row[1]) != i%128 || row[2] != p.Prompts[i] || x.Dup4 != pgDuplicates(letters, 4) || x.Event != qBool(e.Period > 0) || x.Distinct != 48-pgDuplicates(letters, 1) {
						t.Fatal("recombined text", i)
					}
					p.Trials[seed][method] = append(p.Trials[seed][method], riSentence{Text: s, Start: e.Start, Period: e.Period, End: e.Finish + e.Extra, Dup4: x.Dup4, Hits: x.Correct, Bits: x.Bits})
				}
			}
		}
	}
	v.Panels = append(v.Panels, p)
}

// Build one offline reader for four-way role swaps, the 128-character
// controls, and completions after the common forced suffix.
func riStories(t *testing.T, v *riDocument) {
	stInputs(t)
	scenes := stTests()
	for _, h := range scenes {
		item := riScene{Kind: h.Kind, Topic: h.Item + " · " + []string{"貸した", "借りた"}[h.Form%2]}
		for k := range 4 {
			item.Prompts[k] = h.prompt(k)
			item.Answers[k] = h.answer(k)
		}
		v.Scenes = append(v.Scenes, item)
	}
	prose := riSet{ID: "story", Arms: stTextArms, Trials: map[int]map[string][]riSentence{}}
	forced := riSet{ID: "trigger", Arms: stTextArms, Trials: map[int]map[string][]riSentence{}}
	var gold []string
	rnRead(stRoot+"natural.jsonl", func(x namesExcerpt) {
		opening := string([]rune(x.Text)[:16])
		gold = append(gold, ulDigest(x.Text))
		prose.Prompts = append(prose.Prompts, opening)
		forced.Prompts = append(forced.Prompts, opening+"。その時、")
	})
	v.Replies = map[int]map[string][][4]string{}
	for _, seed := range v.Seeds {
		v.Replies[seed] = map[string][][4]string{}
		prose.Trials[seed] = map[string][]riSentence{}
		forced.Trials[seed] = map[string][]riSentence{}
		for _, arm := range stTextArms {
			prefix := stRoot + pgName(arm, seed)
			out := stLoadEval(t, stRoot, arm, seed)
			if len(out.Cases) > 0 {
				data := pgCSV(t, prefix+"-stories-local.csv", 7)
				if len(data) != len(scenes)*4 {
					t.Fatal("story count")
				}
				for j, h := range scenes {
					var replies [4]string
					for k := range 4 {
						x := data[j*4+k]
						if x[0] != h.Kind || qInt(x[1]) != j || qInt(x[2]) != k || x[3] != h.prompt(k) || x[4] != h.answer(k) || stGrade(h, k, x[5]) != out.Cases[j][k] || qInt(x[6]) != out.Cases[j][k].Prefix {
							t.Fatal("story", arm, j, k)
						}
						replies[k] = x[5]
					}
					v.Replies[seed][arm] = append(v.Replies[seed][arm], replies)
				}
			}
			raw := pgCSV(t, prefix+"-local.csv", 5)
			if len(raw) != len(prose.Prompts) {
				t.Fatal("count")
			}
			for j, x := range raw {
				q := out.Ordinary[j]
				a, d := []rune(x[3]), []rune(x[4])
				if x[0] != pgDocs[j/128] || qInt(x[1]) != j%128 || x[2] != prose.Prompts[j] || gold[j] != q.PromptHash || len(a) != 128 || len(d) != 32 || ulDigest(x[3]) != q.Hash || ulDigest(x[4]) != q.ForcedHash || q.AllEvent != qBool(onFirst(a).Period > 0) || q.AllDup4 != pgDuplicates(a, 4) || q.TailEvent != qBool(onFirst(a[80:]).Period > 0) || q.TailDup4 != pgDuplicates(a[80:], 4) || q.Leak != stLeak(x[4]) || q.OpeningLoop != strings.HasPrefix(x[4], "その時、") {
					t.Fatal("ordinary", arm, j)
				}
				y := riSentence{Text: x[3], Period: onFirst(a).Period}
				for _, iv := range lrIntervals {
					cut := a[iv[0]:iv[1]]
					p := onFirst(cut)
					y.Pieces = append(y.Pieces, [4]int{p.Start, p.Period, p.Finish + p.Extra, pgDuplicates(cut, 4)})
				}
				prose.Trials[seed][arm] = append(prose.Trials[seed][arm], y)
				p := onFirst(d)
				forced.Trials[seed][arm] = append(forced.Trials[seed][arm], riSentence{Text: x[4], Start: p.Start, Period: p.Period, End: p.Finish + p.Extra, Dup4: pgDuplicates(d, 4), Hits: qBool(q.Leak)})
			}
		}
	}
	v.Panels = append(v.Panels, prose, forced)
}

// Only the 64 generated characters are shown. Teacher-forced prediction
// scores refer to an independent target and are kept in prediction.csv.
func riCache(t *testing.T, v *riDocument, preview bool) {
	c := pgCodec(t)
	rows := ncRows(t, c, "test")
	var prompts []string
	for _, a := range rows {
		prompts = append(prompts, pgText(c, a[:ncPrefix]))
	}
	bases := []string{"New", "Calm", "Base"}
	if preview {
		bases = []string{"Base"}
	}
	v.Cache = map[string]map[int][6]ncMix{}
	for _, base := range bases {
		panel := riSet{ID: "memory-" + base, Arms: ncModes[:4], Prompts: prompts, Trials: map[int]map[string][]riSentence{}}
		v.Cache[panel.ID] = map[int][6]ncMix{}
		for _, seed := range v.Seeds {
			run := ncRead(t, ncRoot, base, seed)
			ncVerifyText(t, run, rows, c)
			v.Cache[panel.ID][seed] = run.Mix
			data := pgCSV(t, ncRoot+run.Name+"-local.csv", 7)
			trial := map[string][]riSentence{}
			for j, l := range data {
				for k, arm := range panel.Arms {
					r := run.Rows[j].Out[k]
					text := l[k+3]
					event := onFirst([]rune(text))
					trial[arm] = append(trial[arm], riSentence{Text: text, Start: event.Start, Period: event.Period, End: event.Finish + event.Extra, Dup4: r.Dup4, Hits: r.FromPrompt})
				}
			}
			panel.Trials[seed] = trial
		}
		v.Panels = append(v.Panels, panel)
	}
}

// The command uses a separate dense interpolation rather than the local
// experiment's sparse readout. Replay all held-out prompts to detect any
// divergence in tie handling, normalization or history alignment.
func TestRepetitionRecall(t *testing.T) {
	base := os.Getenv("REP_RECALL")
	if base == "" {
		t.Skip("REP_RECALL=Base,New,Calm")
	}
	t.Chdir("../..")
	for _, b := range strings.Split(base, ",") {
		if !slices.Contains(ncBases, b) {
			t.Fatal("unknown model")
		}
		for _, seed := range pgSeeds {
			v := ncRead(t, ncRoot, b, seed)
			m, c, w := ncWeights(t, b, seed)
			if w != v.Weight {
				t.Fatal("model weights")
			}
			rows := pgCSV(t, ncRoot+v.Name+"-local.csv", 7)
			if len(rows) != 2*ncN {
				t.Fatal("rows")
			}
			pgParallel(len(rows), func(j int) {
				for k := 1; k <= 2; k++ {
					mix := v.Mix[k]
					got, e := recallText(m, c, rows[j][2], ncGen, mix.Lambda, mix.Scale)
					if e != nil || got != rows[j][3+k] || ulDigest(got) != v.Rows[j].Out[k].Hash {
						t.Errorf("model %s row %d mode %s %v", v.Name, j, ncModes[k], e)
					}
				}
			})
			fmt.Println(v.Name, "checked Count, Key", len(rows)*2)
		}
	}
}

// Find two disjoint occurrences of a longest repeated substring.
// At a fixed distance, a run can contribute at most that distance.
// Ties use the earliest first occurrence, then the earliest second one.
// The offsets are rune indices relative to the selected interval.
func riPhrase(s []rune) (best [3]int) {
	for d := 1; d < len(s); d++ {
		n := 0
		for i := 0; i+d < len(s); i++ {
			if s[i] != s[i+d] {
				n = 0
				continue
			}
			n = min(n+1, d)
			at := i - n + 1
			if n > best[2] || n == best[2] && at < best[0] {
				best = [3]int{at, at + d, n}
			}
		}
	}
	return
}

// A reading aid added after inspecting examples. No thresholds used
// for training, sampling, or the original measurements are changed.
func riPhrases(t *testing.T, v *riDocument) []byte {
	var b bytes.Buffer
	fmt.Fprintln(&b, "panel,seed,arm,first,last,rows,cycle,repeat12,repeat12_without_cycle")
	for _, p := range v.Panels {
		for _, seed := range v.Seeds {
			for _, arm := range p.Arms {
				rows := p.Trials[seed][arm]
				if len(rows) == 0 || len(rows) != len(p.Prompts) {
					t.Fatal("reading aid: missing rows", p.ID, seed, arm)
				}
				cuts := [][2]int{{0, utf8.RuneCountInString(rows[0].Text)}}
				if len(rows[0].Pieces) > 0 {
					cuts = lrIntervals[:]
				}
				for k, cut := range cuts {
					cycle, twice, miss := 0, 0, 0
					for i := range rows {
						x := &rows[i]
						seq := []rune(x.Text)
						if len(seq) != cuts[len(cuts)-1][1] {
							t.Fatal("reading aid: interval", p.ID, seed, arm, i)
						}
						short := x.Period > 0
						if len(x.Pieces) > 0 {
							short = x.Pieces[k][1] > 0
						}
						r := riPhrase(seq[cut[0]:cut[1]])
						x.Phrases = append(x.Phrases, r)
						cycle += qBool(short)
						twice += qBool(r[2] >= 12)
						miss += qBool(!short && r[2] >= 12)
					}
					fmt.Fprintf(&b, "%s,%d,%s,%d,%d,%d,%d,%d,%d\n", p.ID, seed, arm, cut[0]+1, cut[1], len(rows), cycle, twice, miss)
				}
			}
		}
	}
	return b.Bytes()
}

func TestRepetitionPhrase(t *testing.T) {
	check := func(s []rune) {
		var want [3]int
		for i := range s {
			for j := i + 1; j < len(s); j++ {
				for n := 1; i+n <= j && j+n <= len(s); n++ {
					if !slices.Equal(s[i:i+n], s[j:j+n]) {
						break
					}
					if n > want[2] {
						want = [3]int{i, j, n}
					}
				}
			}
		}
		if got := riPhrase(s); got != want {
			t.Fatalf("%q: got %v, want %v", string(s), got, want)
		}
	}
	for n := 0; n <= 10; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			s := make([]rune, n)
			for i := range s {
				s[i] = []rune("字𠮷")[(mask>>i)&1]
			}
			check(s)
		}
	}
	check([]rune("体の下には、体の下にある。そのため、体の下には、体の下にある。"))
	for _, n := range []int{23, 24, 25, 128} {
		s := []rune(strings.Repeat("雨", n))
		check(s)
		if riPhrase(s)[2] != n/2 {
			t.Fatal("overlap", n)
		}
	}
}
