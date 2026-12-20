package prepare

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ieee0824/pi-llm/internal/replay"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/unicode/norm"
)

type book struct {
	ID, Author, URL, SHA256, Split string
	Chars, Start, Used             int
}

var (
	bookID    = regexp.MustCompile("^[0-9]+$")
	sourceURL = regexp.MustCompile(`^https://www\.aozora\.gr\.jp/cards/[0-9]+/files/[a-zA-Z0-9_-]+\.zip$`)
	footer    = regexp.MustCompile("(?m)^(底本|入力)[：:]")
	divider   = regexp.MustCompile("(?m)^-{10,} *$")
	notes     = regexp.MustCompile("※?［＃[^］]*］|《[^》]*》|｜")
)

func limited(r io.ReadCloser) ([]byte, error) {
	defer r.Close()
	const limit = 16 << 20
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if len(b) > limit {
		return nil, fmt.Errorf("book exceeds size limit")
	}
	return b, e
}

func archive(b book, fetch bool) ([]byte, error) {
	if !bookID.MatchString(b.ID) || !sourceURL.MatchString(b.URL) {
		return nil, fmt.Errorf("invalid book source %q", b.ID)
	}
	path := "hundred/books/" + b.ID + ".zip"
	data, e := os.ReadFile("build/" + path)
	if os.IsNotExist(e) {
		data, e = os.ReadFile(root + path)
	}
	downloaded := false
	if os.IsNotExist(e) && fetch {
		time.Sleep(350 * time.Millisecond)
		client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.Get(b.URL)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			return nil, fmt.Errorf("%s: %s", b.URL, res.Status)
		}
		data, e = limited(res.Body)
		downloaded = true
	}
	if e != nil {
		return nil, e
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != b.SHA256 {
		return nil, fmt.Errorf("SHA256 mismatch for %s", b.ID)
	}
	if downloaded {
		e = save(path, data)
	}
	return data, e
}

func clean(raw []byte) (string, error) {
	decoded, e := japanese.ShiftJIS.NewDecoder().Bytes(raw)
	if e != nil {
		return "", e
	}
	s := strings.ReplaceAll(string(decoded), "\r", "")
	s = footer.Split(s, 2)[0]
	if parts := divider.Split(s, 3); len(parts) == 3 {
		s = parts[2]
	} else if _, body, ok := strings.Cut(s, "\n\n"); ok {
		s = body
	}
	s = norm.NFC.String(notes.ReplaceAllString(s, ""))
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if utf8.RuneCountInString(strings.TrimSpace(line)) > 2 {
			lines = append(lines, strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) {
					return -1
				}
				return r
			}, line))
		}
	}
	return strings.Join(lines, "\n"), nil
}

func extract(data []byte) (string, error) {
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return "", e
	}
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, ".txt") {
			r, e := f.Open()
			if e != nil {
				return "", e
			}
			raw, e := limited(r)
			if e != nil {
				return "", e
			}
			return clean(raw)
		}
	}
	return "", fmt.Errorf("missing text in archive")
}

func literature(old, synthetic []string, fetch bool) error {
	manifest, e := os.ReadFile("ja/hundred/manifest.json")
	if e != nil {
		return e
	}
	var books []book
	if e = json.Unmarshal(manifest, &books); e != nil {
		return e
	}
	rng := replay.NewRandom(100)
	var train, test []string
	var singles, pairs counter
	texts := map[string][]rune{}
	for _, b := range books {
		data, e := archive(b, fetch)
		if e != nil {
			return e
		}
		s, e := extract(data)
		if e != nil {
			return e
		}
		t := []rune(strings.ReplaceAll(s, "\n", ""))
		if len(t) != b.Chars {
			return fmt.Errorf("%s: %d characters, expected %d", b.ID, len(t), b.Chars)
		}
		if e = save("hundred/books/"+b.ID+".txt", []byte(s)); e != nil {
			return e
		}
		if b.Split == "test" {
			test = append(test, string(t))
			continue
		}
		start := rng.Below(max(1, len(t)-79999))
		if b.Split != "train" || start != b.Start || b.Used != min(len(t), 80000) {
			return fmt.Errorf("invalid split or window %s", b.ID)
		}
		texts[b.ID] = t
		t = t[start : start+b.Used]
		train = append(train, string(t))
		for i, c := range t {
			singles.add(string(c), 1)
			if i > 0 && !punctuation(c) && !punctuation(t[i-1]) {
				pairs.add(string(t[i-1:i+1]), 1)
			}
		}
	}
	var v []string
	keep := map[string]bool{}
	add := func(s string) {
		if !keep[s] && len(v) < 4800 {
			keep[s] = true
			v = append(v, s)
		}
	}
	add("□")
	for _, s := range old {
		if utf8.RuneCountInString(s) == 1 {
			add(s)
		}
	}
	for _, s := range singles.ranked() {
		if singles.freq[s] >= 2 {
			add(s)
		}
	}
	for _, s := range pairs.ranked() {
		a, b := utf8.DecodeRuneInString(s)
		if keep[string(a)] && keep[s[b:]] {
			v = append(v, s)
			if len(v) == 8189 {
				break
			}
		}
	}
	if len(v) != 8189 {
		return fmt.Errorf("insufficient vocabulary")
	}
	ids := lookup(v)
	windows := func(src []string, full bool) [][]int {
		var rows [][]int
		for _, s := range src {
			seq := encode(s, ids, 2, 3)
			for len(seq) > 0 {
				n := min(len(seq), 63)
				if !full || n == 63 {
					rows = append(rows, seq[:n])
				}
				seq = seq[n:]
			}
		}
		return rows
	}
	val := windows(test, true)
	if len(val) < 256 {
		return fmt.Errorf("insufficient validation data")
	}
	shuffle(rng, val)
	rows := windows(train, false)
	stats := map[string]int{"books": len(train), "held_out_books": len(test), "singles": len(keep), "windows": len(rows), "rehearsal": len(synthetic), "unknown": 0}
	for _, s := range train {
		stats["characters"] += utf8.RuneCountInString(s)
	}
	seen := map[int]bool{}
	for _, seq := range rows {
		stats["tokens"] += len(seq)
		for _, id := range seq {
			seen[id] = true
			if id == 3 {
				stats["unknown"]++
			}
		}
	}
	stats["unique"] = len(seen)
	shuffle(rng, rows)
	for _, s := range synthetic {
		seq := encode(s, ids, 2, 3)
		rows = append(rows, seq[:min(len(seq), 63)])
	}
	shuffle(rng, rows)
	stats["repeat_padding"] = (-len(rows)) & 31
	rows = append(rows, rows[:stats["repeat_padding"]]...)
	stats["steps"] = len(rows) / 32
	if e = saveJSON("hundred/data", stats); e != nil {
		return e
	}
	data := append(val[:256:256], rows...)
	var validation []byte
	for i, seq := range data {
		row := make([]int, 65)
		row[0] = 1
		copy(row[1:], seq)
		last, _ := utf8.DecodeLastRuneInString(v[seq[len(seq)-1]-3])
		if strings.ContainsRune("。！？」", last) {
			row[len(seq)+1] = 2
		}
		data[i] = row
		if i >= 128 && i < 256 {
			validation = appendIDs(validation, row[:64])
		}
	}
	if e = save("hundred/manifest.json", manifest); e != nil {
		return e
	}
	if e = save("hundred/validation.u16", validation); e != nil {
		return e
	}
	if e = saveJSON("hundred/tokens", v); e != nil {
		return e
	}
	if e = saveJSON("hundred/dataset", data); e != nil {
		return e
	}
	if e = contextCases(data, test, ids); e != nil {
		return e
	}
	fmt.Printf("hundred: %d train books, %d held out, %d rows\n", len(train), len(test), len(data))
	for _, focused := range []bool{false, true} {
		if e = adapt(books, texts, ids, data, focused); e != nil {
			return e
		}
	}
	return nil
}

// Select 45M adaptation windows after excluding every original 63-token span.
func adapt(books []book, texts map[string][]rune, ids map[string]int, data [][]int, focused bool) error {
	rng := replay.NewRandom(45)
	authors := []string{"宮沢賢治", "太宰治", "芥川竜之介", "夏目漱石", "寺田寅彦"}
	bins := map[string][][]int{}
	var windows [][]int
	for _, b := range books {
		if b.Split != "train" {
			continue
		}
		t := texts[b.ID]
		parts := [][]rune{t[:b.Start], t[b.Start+b.Used:]}
		if focused {
			if !slices.Contains(authors, b.Author) {
				continue
			}
			parts = [][]rune{t}
		}
		for _, part := range parts {
			seq := encode(string(part), ids, 2, 3)
			start := 0
			if focused {
				start = rng.Below(63)
			}
			for j := start; j+63 <= len(seq); j += 63 {
				row := seq[j : j+63]
				if focused {
					bins[b.Author] = append(bins[b.Author], row)
				} else {
					windows = append(windows, row)
				}
			}
		}
	}
	name := "merged/rows"
	if focused {
		name = "merged/authors/rows"
		for _, a := range authors {
			p := bins[a]
			shuffle(rng, p)
			windows = append(windows, p[:min(len(p), 650)]...)
		}
	}
	shuffle(rng, windows)
	seen := map[[63]int]bool{}
	for _, r := range data {
		seen[[63]int(r[1:64])] = true
	}
	var rows [][]int
	for _, w := range windows {
		k := [63]int(w)
		if seen[k] {
			continue
		}
		seen[k] = true
		row := make([]int, 65)
		row[0] = 1
		copy(row[1:], w)
		rows = append(rows, row)
		if len(rows) == 2560 {
			return saveJSON(name, rows)
		}
	}
	return fmt.Errorf("%s: insufficient distinct windows", name)
}
