package prepare

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const longDir = "build/long-ja/library/"

type longBook struct {
	ID, Name, Author, URL, Split, SHA256 string
	Chars                                int
}

// Use only single-author, Japanese, modern-spelling fiction, excluding
// all original book IDs and titles. Keep whole authors for blind tests.
func TestLongBooks(t *testing.T) {
	mode := os.Getenv("LONG_BOOKS")
	if mode == "" {
		t.Skip("set LONG_BOOKS=list,fetch or verify")
	}
	t.Chdir("../..")
	check := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	if mode == "verify" {
		b, e := os.ReadFile(longDir + "catalog.json")
		check(e)
		var books []longBook
		check(json.Unmarshal(b, &books))
		for _, v := range books {
			raw, e := os.ReadFile(longDir + v.ID + ".zip")
			check(e)
			if fmt.Sprintf("%x", sha256.Sum256(raw)) != v.SHA256 {
				t.Fatal(v.ID)
			}
			s, e := extract(raw)
			check(e)
			if utf8.RuneCountInString(strings.ReplaceAll(s, "\n", "")) != v.Chars {
				t.Fatal(v.ID)
			}
		}
		return
	}
	old, e := os.ReadFile("ja/hundred/manifest.json")
	check(e)
	var orig []struct{ ID, Title, Author string }
	check(json.Unmarshal(old, &orig))
	ids, titles, known := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, v := range orig {
		ids[v.ID] = true
		titles[v.Title] = true
		known[v.Author] = true
	}
	z, e := zip.OpenReader(longDir + "index.zip")
	check(e)
	defer z.Close()
	if len(z.File) != 1 {
		t.Fatal(len(z.File))
	}
	in, e := z.File[0].Open()
	check(e)
	defer in.Close()
	rows, e := csv.NewReader(in).ReadAll()
	check(e)
	if len(rows) == 0 || len(rows[0]) < 47 || rows[0][45] != "テキストファイルURL" {
		t.Fatal("catalog format")
	}
	freq := map[string]int{}
	for _, r := range rows[1:] {
		freq[r[0]]++
	}
	by := map[string][]longBook{}
	for _, r := range rows[1:] {
		id, author, url := r[0], r[15]+r[16], r[45]
		if ids[id] || titles[r[1]] || freq[id] != 1 || !bookID.MatchString(id) || !sourceURL.MatchString(url) || !strings.Contains(r[8], "913") || r[9] != "新字新仮名" || r[10] != "なし" || r[26] != "なし" || r[23] != "著者" {
			continue
		}
		by[author] = append(by[author], longBook{ID: id, Name: r[1], Author: author, URL: url})
	}
	var authors []string
	for k := range by {
		authors = append(authors, k)
	}
	slices.Sort(authors)
	slices.SortStableFunc(authors, func(a, b string) int { return len(by[b]) - len(by[a]) })
	if mode == "list" {
		for _, a := range authors {
			fmt.Println(a, len(by[a]), known[a])
		}
		return
	}
	if mode != "fetch" {
		t.Fatal(mode)
	}
	// Hold out authors absent from the original corpus. Never mix their
	// titles into the training queue even if an archive is unavailable.
	reserve := map[string]bool{}
	for _, a := range authors {
		if !known[a] && len(by[a]) >= 5 && len(reserve) < 12 {
			reserve[a] = true
		}
	}
	var queue []longBook
	for pass := range 16 {
		for _, a := range authors {
			if pass >= len(by[a]) || len(by[a]) < 4 || reserve[a] && pass >= 3 {
				continue
			}
			v := by[a][pass]
			if titles[v.Name] {
				continue
			}
			titles[v.Name] = true
			v.Split = "train"
			if reserve[a] {
				v.Split = "holdout"
			}
			queue = append(queue, v)
		}
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var catalog []longBook
	totals := map[string]int{}
	fails := 0
	for i, v := range queue {
		if i >= 400 || totals["train"] >= 12000000 {
			break
		}
		key := longDir + v.ID
		raw, err := os.ReadFile(key + ".zip")
		if os.IsNotExist(err) {
			time.Sleep(2 * time.Second)
			resp, e := client.Get(v.URL)
			if e != nil {
				fmt.Println(v.ID, e)
				fails++
			} else if resp.StatusCode != 200 {
				resp.Body.Close()
				if resp.StatusCode == 429 || resp.StatusCode == 403 {
					t.Fatalf("stopped at %s", resp.Status)
				}
				fmt.Println(v.ID, resp.Status)
				fails++
			} else {
				raw, err = limited(resp.Body)
			}
			if fails >= 5 {
				t.Fatal("consecutive download errors")
			}
			if err != nil {
				continue
			}
		} else {
			check(err)
		}
		s, e := extract(raw)
		if e != nil {
			fmt.Println(v.ID, e)
			continue
		}
		fails = 0
		check(os.WriteFile(key+".zip", raw, 0600))
		v.Chars = utf8.RuneCountInString(strings.ReplaceAll(s, "\n", ""))
		if v.Chars < 1024 || strings.ContainsRune(s, '�') {
			continue
		}
		check(os.WriteFile(key+".txt", []byte(s), 0600))
		v.SHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
		catalog = append(catalog, v)
		totals[v.Split] += v.Chars
		b, e := json.MarshalIndent(catalog, "", "  ")
		check(e)
		check(os.WriteFile(longDir+"catalog.tmp", b, 0600))
		check(os.Rename(longDir+"catalog.tmp", longDir+"catalog.json"))
		if len(catalog)%20 == 0 {
			fmt.Println(i, len(catalog), totals)
		}
	}
	fmt.Println("finished", len(catalog), totals)
}
