//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type mpEvalData struct {
	rsResult
	Part             string
	Years, GoldYears [256]bool
}

func mpYear(text string) bool {
	digits := 0
	for _, ch := range text {
		if ch == '年' && digits == 4 {
			return true
		}
		if (ch >= '０' && ch <= '９') || (ch >= '0' && ch <= '9') {
			digits++
		} else {
			digits = 0
		}
	}
	return false
}
func TestMoreProseYear(t *testing.T) {
	for s, want := range map[string]bool{"年": false, "三千年": false, "1999年": true, "12４５年": true, "昭和２７年": false, "１９９４年に": true, "77777年": false, "2000,年": false} {
		if mpYear(s) != want {
			t.Fatal(s)
		}
	}
}

func mpModel(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if arm == "Base" {
		return ulLoad(t, arm, seed)
	}
	name := pgName(arm, seed)
	r := mpLoadRun(t, mpRoot, name)
	m, c, e := loadPixel(mpRoot + name)
	mustWiki(e)
	if pgHash(t, mpRoot+name+".safetensors") != r.Weight || c.Alphabet != pgCodec(t).Alphabet || c.Mode != "A" || c.Loop != "W2" || m.count() != r.Params || m.f != 320 || m.query != queryValue {
		t.Fatal("model", name)
	}
	return m, c, r.Weight
}
func mpReadEval(t *testing.T, path, name, part string) mpEvalData {
	return mpReadScores(t, path, name, part, mpDigest)
}
func mpReadScores(t *testing.T, path, name, part, digest string) mpEvalData {
	var v mpEvalData
	pgJSON(path+name+"-"+part+"-eval.json", &v)
	if v.Name != name || v.Part != part || len(v.Weight) != 64 || v.Input != digest || len(v.Cases) != 256 || len(v.Truth) != 256 || len(v.Output) != 256 || v.Trigrams < 1 {
		t.Fatal("evaluation", name, part)
	}
	return v
}
func mpScore(t *testing.T, m *model, c pixelCodec, tri rsTri, rows [][]symbol, name, part, weight, root, digest string) {
	if len(rows) != 256 || len(digest) != 64 {
		t.Fatal("natural split")
	}
	start := time.Now()
	stem := root + name + "-" + part
	if _, e := os.Stat(stem + "-eval.json"); e == nil {
		v := mpReadScores(t, root, name, part, digest)
		if weight != v.Weight || v.Trigrams != len(tri) {
			t.Fatal("digest")
		}
		csvRows := pgCSV(t, stem+"-local.csv", 5)
		if len(csvRows) != len(rows) {
			t.Fatal("local row count")
		}
		for i, seq := range rows {
			line := csvRows[i]
			truth := pgText(c, seq[16:64])
			if v.Cases[i].Window != ulDigest(pgText(c, seq)) || v.GoldYears[i] != mpYear(truth) || v.Truth[i] != tri.counters([]rune(truth)) || line[0] != pgDocs[i/128] || qInt(line[1]) != i%128 || line[2] != pgText(c, seq[:16]) || ulDigest(line[3]) != v.Cases[i].Output || v.Years[i] != mpYear(line[3]) || v.Output[i] != tri.counters([]rune(line[3])) || qInt(line[4]) != v.Cases[i].Dup4 || onFirst([]rune(line[3])) != v.Cases[i].Event {
				t.Fatal("changed evaluation", i)
			}
		}
		fmt.Println("checked", name, part)
		return
	} else if !os.IsNotExist(e) {
		t.Fatal(e)
	}
	v := mpEvalData{rsResult: rsResult{name, weight, digest, len(tri), make([]ulCase, 256), make([]rsText, 256), make([]rsText, 256)}, Part: part}
	local := make([]string, 256)
	pgParallel(len(rows), func(i int) {
		v.Cases[i], local[i] = ulPredict(m, c, rows, i)
		original := pgText(c, rows[i][16:64])
		v.Truth[i] = tri.counters([]rune(original))
		v.Output[i] = tri.counters([]rune(local[i]))
		v.GoldYears[i] = mpYear(original)
		v.Years[i] = mpYear(local[i])
	})
	var log strings.Builder
	w := csv.NewWriter(&log)
	mustWiki(w.Write([]string{"source", "row", "opening", "completion", "dup4"}))
	var all ulRates
	for i, r := range v.Cases {
		prompt := pgText(c, rows[i][:16])
		if i%64 == 0 && pgSelectors[0].generate(m, c, prompt, 1101, 48) != local[i] {
			t.Fatal("greedy disagreement", name, part, i)
		}
		mustWiki(w.Write([]string{pgDocs[i/128], fmt.Sprint(i % 128), prompt, local[i], fmt.Sprint(r.Dup4)}))
		all.add(r)
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(stem+"-local.csv", []byte(log.String()), 0600))
	mustWiki(saveJSON(stem+"-eval.json", v))
	fmt.Printf("%s %s %s bpc=%.7f hits=%d/16384 any=%d/256 dup4=%d/11520 %.1fs\n", time.Now().Format(time.RFC3339), name, part, all.natural.bpc(), all.natural.Hits, all.any, all.dup4, time.Since(start).Seconds())
}

func TestMoreProseEval(t *testing.T) {
	k := os.Getenv("PROSE_EVAL")
	if k == "" {
		t.Skip("PROSE_EVAL=42,77,123")
	}
	t.Chdir("../..")
	arms := mpArms
	if a := os.Getenv("PROSE_ARMS"); a != "" {
		arms = strings.Split(a, ",")
	}
	parts := []string{"test", "reserve"}
	if p := os.Getenv("PROSE_PART"); p != "" {
		parts = []string{p}
	}
	tri := rsIndex(t)
	for _, part := range parts {
		if part != "test" && part != "reserve" {
			t.Fatal("part")
		}
		r := mpRead(t, pgCodec(t), part)
		rows := append(slices.Clone(r[0]), r[1]...)
		for _, seed := range ulSeed(k) {
			for _, arm := range arms {
				if !slices.Contains(mpArms, arm) {
					t.Fatal("arm")
				}
				m, c, w := mpModel(t, arm, seed)
				mpScore(t, m, c, tri, rows, pgName(arm, seed), part, w, mpRoot, mpDigest)
			}
		}
	}
}
