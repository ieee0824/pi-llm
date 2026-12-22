//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
)

const sbFolder = "build/repetition-onset/"

type sbProb struct {
	P          [3]float64
	Top        [3]int
	ForcedBits float64
}

func sbForce(t *testing.T, c pixelCodec, d *pixelDecoder, sep rune, word string) sbProb {
	w := c.encode(word)
	if len(w) != 4 {
		t.Fatal(word)
	}
	id := w[0][0] - 256
	z := c.encode(string(sep))[0]
	x := namesLogits(d, z)[256:]
	var a sbProb
	for j := range 3 {
		a.P[j] = math.Exp2(-namesLoss(x, id))
		a.Top[j] = qBool(namesTop(x) == id)
		if j == 2 {
			break
		}
		for _, s := range w {
			if j == 0 {
				a.ForcedBits += namesLoss(x, s[0]-256)
			}
			x = namesLogits(d, s)[256:]
		}
	}
	return a
}

func sbIntervene(t *testing.T, m *model, c pixelCodec, arm string) {
	test := pgRead(t, c, "test")
	var data strings.Builder
	fmt.Fprintln(&data, "source,row,word,stop_bits,comma_bits,stop_p0,comma_p0,stop_p1,comma_p1,stop_p2,comma_p2,stop_top0,comma_top0,stop_top1,comma_top1,stop_top2,comma_top2")
	for doc, rows := range test {
		used := 0
		for j := 256; j < len(rows) && used < 64; j++ {
			prefix := rows[j][:16]
			last := c.letters[prefix[15][0]-256]
			if !unicode.In(last, unicode.Han, unicode.Hiragana, unicode.Katakana) {
				continue
			}
			d := decoder(m, c)
			for _, s := range prefix {
				d.push(s)
			}
			for _, word := range phraseList[:2] {
				a, b := sbForce(t, c, rnFork(d), '。', word), sbForce(t, c, rnFork(d), '、', word)
				fmt.Fprintf(&data, "%s,%d,%s,%.12g,%.12g", pgDocs[doc], j, word, a.ForcedBits, b.ForcedBits)
				for i := range 3 {
					fmt.Fprintf(&data, ",%.12g,%.12g", a.P[i], b.P[i])
				}
				for i := range 3 {
					fmt.Fprintf(&data, ",%d,%d", a.Top[i], b.Top[i])
				}
				fmt.Fprintln(&data)
			}
			used++
		}
		if used != 64 {
			t.Fatal("missing prefixes", doc, used)
		}
	}
	mustWiki(os.WriteFile(sbFolder+arm+"-marks.csv", []byte(data.String()), 0644))
}

func sbTeacher(t *testing.T, m *model, c pixelCodec, arm string) {
	var data strings.Builder
	fmt.Fprintln(&data, "source,row,word,offset,position,gold_is_so,top_is_so,p_so,correct,gold_bits")
	for doc, rows := range pgRead(t, c, "train") {
		for _, word := range phraseList[:2] {
			w := c.encode(word)
			id := w[0][0] - 256
			for i, s := range rows {
				for j := 0; j+len(w) < len(s); j++ {
					if s[j] != w[0] || !slices.Equal(s[j:j+len(w)], w) {
						continue
					}
					end := j + len(w)
					d := decoder(m, c)
					for _, z := range s[:end-1] {
						d.push(z)
					}
					y := namesLogits(d, s[end-1])[256:]
					gold, top := s[end][0]-256, namesTop(y)
					pos := 0
					if j > 0 {
						pos = sbClass(c.letters[s[j-1][0]-256])
					}
					fmt.Fprintf(&data, "%s,%d,%s,%d,%s,%d,%d,%.12g,%d,%.12g\n", pgDocs[doc], i, word, j, sbPositions[pos], qBool(gold == id), qBool(top == id), math.Exp2(-namesLoss(y, id)), qBool(gold == top), namesLoss(y, gold))
				}
			}
		}
		fmt.Println("scored contexts", arm, pgDocs[doc])
	}
	mustWiki(os.WriteFile(sbFolder+arm+"-contexts.csv", []byte(data.String()), 0644))
}

func TestRepPositionProbe(t *testing.T) {
	seeds := midSeeds(t, "ONSET_PROBE")
	for _, s := range seeds {
		arm := pgName("Target", s)
		m, c, r := pgChecked(t, arm)
		sbIntervene(t, m, c, arm)
		fmt.Println("controlled endings", arm)
		sbTeacher(t, m, c, arm)
		if r.WeightHash != pgHash(t, pgRoot+arm+".safetensors") {
			t.Fatal("weights changed")
		}
		fmt.Println("completed", arm)
	}
}
