//go:build darwin && cgo && metal

package train

import (
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// JMnedict includes surnames, whole personal names, places and companies.
// Keep only spellings with a reading that applies to this particular form.
// Types and re_restr are from the DTD of EDRDG's JMnedict.xml.gz.
func namesGiven(r io.Reader, use func(string)) error {
	d := xml.NewDecoder(r)
	d.Entity = map[string]string{}
	for _, id := range strings.Fields("char company creat dei doc ev fem fict given group leg masc myth obj organization oth person place product relig serv ship station surname unclass work") {
		d.Entity[id] = id
	}
	for {
		v, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		start, ok := v.(xml.StartElement)
		if !ok || start.Name.Local != "entry" {
			continue
		}
		var e struct {
			Spelling []string `xml:"k_ele>keb"`
			Type     []string `xml:"trans>name_type"`
			Read     []struct {
				Text string   `xml:"reb"`
				Only []string `xml:"re_restr"`
			} `xml:"r_ele"`
		}
		if err := d.DecodeElement(&e, &start); err != nil {
			return err
		}
		if !slices.Contains(e.Type, "given") && !slices.Contains(e.Type, "fem") && !slices.Contains(e.Type, "masc") {
			continue
		}
		for _, spelling := range e.Spelling {
			for _, reading := range e.Read {
				if reading.Text != "" && (len(reading.Only) == 0 || slices.Contains(reading.Only, spelling)) {
					use(spelling)
					break
				}
			}
		}
	}
}

func TestRailNamesGiven(t *testing.T) {
	var got []string
	input := `<JMnedict>
	<entry><k_ele><keb>山田</keb></k_ele><r_ele><reb>やまだ</reb></r_ele><trans><name_type>&surname;</name_type></trans></entry>
	<entry><k_ele><keb>太朗</keb></k_ele><k_ele><keb>太郎</keb></k_ele><r_ele><reb>たろう</reb><re_restr>太郎</re_restr></r_ele><trans><name_type>&masc;</name_type></trans></entry>
	<entry><k_ele><keb>花子</keb></k_ele><r_ele><reb>はなこ</reb></r_ele><trans><name_type>&place;</name_type></trans><trans><name_type>&fem;</name_type></trans></entry>
	</JMnedict>`
	if err := namesGiven(strings.NewReader(input), func(s string) { got = append(got, s) }); err != nil || !slices.Equal(got, []string{"太郎", "花子"}) {
		t.Fatal(got, err)
	}
}

// A constructive feasibility check only. Failure of the greedy search is
// inconclusive. Sort ties by code point so iteration order cannot change it.
func namesDictGrid(available map[[2]rune]bool) ([]rune, []rune) {
	const excluded = namesFirst + namesLast + qNames
	edges := map[rune]map[rune]bool{}
	for p := range available {
		a, b := p[0], p[1]
		if a == b || strings.ContainsRune(excluded, a) || strings.ContainsRune(excluded, b) {
			continue
		}
		if edges[a] == nil {
			edges[a] = map[rune]bool{}
		}
		edges[a][b] = true
	}
	keys := slices.Sorted(maps.Keys(edges))
	slices.SortStableFunc(keys, func(a, b rune) int { return len(edges[b]) - len(edges[a]) })
	for _, a := range keys {
		if len(edges[a]) < 12 {
			break
		}
		first, common := []rune{a}, slices.Sorted(maps.Keys(edges[a]))
		for len(first) < 12 {
			var best rune
			top := 11
			for _, r := range keys {
				if len(edges[r]) <= top {
					break
				}
				if slices.Contains(first, r) {
					continue
				}
				count := 0
				for _, v := range common {
					count += qBool(edges[r][v])
				}
				if count > top {
					best, top = r, count
				}
			}
			if best == 0 {
				break
			}
			first = append(first, best)
			common = slices.DeleteFunc(common, func(r rune) bool { return !edges[best][r] })
		}
		if len(first) == 12 {
			return first, common[:12]
		}
	}
	return nil, nil
}

// This inventory is separate from training. No test outcome is used for
// selection and only aggregate counts are written.
func TestRailNamesDictionary(t *testing.T) {
	if os.Getenv("RN_DICTIONARY") != "inspect" {
		t.Skip("RN_DICTIONARY=inspect")
	}
	t.Chdir("../..")
	_, c := namesLoad(t, "Base")
	path := namesTextRoot + "JMnedict.xml.gz"
	t.Log(strings.TrimSpace(namesFileHash(path)))
	f, err := os.Open(path)
	mustWiki(err)
	defer f.Close()
	z, err := gzip.NewReader(f)
	mustWiki(err)
	defer z.Close()
	type pair = [2]rune
	two := map[pair]bool{}
	vocab := map[pair]bool{}
	mustWiki(namesGiven(z, func(s string) {
		v := []rune(s)
		if len(v) != 2 || !unicode.Is(unicode.Han, v[0]) || !unicode.Is(unicode.Han, v[1]) {
			return
		}
		two[pair(v)] = true
		_, a := c.ids[v[0]]
		_, b := c.ids[v[1]]
		if a && b {
			vocab[pair(v)] = true
		}
	}))
	if len(two) == 0 {
		t.Fatal("no given names")
	}
	var report strings.Builder
	fmt.Fprintln(&report, "stage,matched,total")
	record := func(label string, matches, total int) { fmt.Fprintf(&report, "%s,%d,%d\n", label, matches, total) }
	record("in_vocabulary", len(vocab), len(two))
	for i, label := range []string{"known", "devE", "testE", "reserveE"} {
		matched, n := 0, 0
		for j := range 12 {
			for off := range 12 {
				if []int{0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 2, 3}[off] != i {
					continue
				}
				key := pair([]rune(namesGrid(j, off)))
				matched += qBool(vocab[key])
				delete(vocab, key)
				n++
			}
		}
		record(label, matched, n)
	}
	drop := func(seq []rune) {
		for i := 1; i < len(seq); i++ {
			delete(vocab, pair{seq[i-1], seq[i]})
		}
	}
	n := len(vocab)
	for _, book := range namesBookPool(t, c, map[string][]namesExcerpt{}) {
		drop(book)
	}
	record("remaining_after_grid_and_aozora", len(vocab), n)
	n = len(vocab)
	for _, row := range fitExamples() {
		for i, p := range row.Prompt {
			drop([]rune(p + row.End[i]))
		}
	}
	record("remaining_after_w2", len(vocab), n)
	corpus := namesTextData(t, c)
	for _, part := range []string{"Wiki-train", "Book-train"} {
		n = len(vocab)
		for _, row := range corpus[part] {
			drop([]rune(row.Text))
		}
		record("remaining_after_"+part, len(vocab), n)
	}
	first, last := namesDictGrid(vocab)
	picked := map[pair]bool{}
	for _, a := range first {
		for _, b := range last {
			k := pair{a, b}
			if a == b || picked[k] || !vocab[k] || strings.ContainsAny(string(k[:]), namesFirst+namesLast+qNames) {
				t.Fatal("invalid grid")
			}
			picked[k] = true
		}
	}
	record("new_disjoint_grid", len(picked), 144)
	fmt.Print(report.String())
	namesSaveTable(t, namesTextRoot, "dictionary", report.String())
}
