package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const longRoot = "build/long-ja/"

func readLong(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func saveLong(t *testing.T, name, body string) {
	t.Helper()
	if e := os.WriteFile("experiments/2026-12-20-long-generation-"+name, []byte(body), 0644); e != nil {
		t.Fatal(e)
	}
}
func scoreValue(t *testing.T, s string) float64 {
	x, e := strconv.ParseFloat(s, 64)
	if e != nil {
		t.Fatal(e)
	}
	return x
}

type passageScore struct{ bits, hits, tokens float64 }

func (p passageScore) stats() (float64, float64) { return p.bits / p.tokens, 100 * p.hits / p.tokens }
func (p *passageScore) add(x passageScore)       { p.bits += x.bits; p.hits += x.hits; p.tokens += x.tokens }

func TestLongSummary(t *testing.T) {
	if os.Getenv("LONG_SUMMARY") == "" {
		t.Skip("LONG_SUMMARY required")
	}
	t.Chdir("../..")
	var manifest []struct{ ID, Author, Split string }
	if e := json.Unmarshal(readLong(t, longRoot+"library/catalog.json"), &manifest); e != nil {
		t.Fatal(e)
	}
	authors := map[string]string{}
	for _, b := range manifest {
		if b.Split == "holdout" {
			authors[b.ID] = b.Author
		}
	}
	var summary, byAuthor strings.Builder
	fmt.Fprintln(&summary, "condition,quarter,bits_per_token,accuracy_pct,tokens")
	fmt.Fprintln(&byAuthor, "condition,author,quarter,bits_per_token,accuracy_pct,tokens")
	conditions := map[string]map[string]passageScore{}
	paths, e := filepath.Glob(longRoot + "*.csv")
	if e != nil {
		t.Fatal(e)
	}
	var ref []string
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".csv")
		rows, e := csv.NewReader(strings.NewReader(string(readLong(t, path)))).ReadAll()
		if e != nil {
			t.Fatal(path, e)
		}
		if len(rows) < 2 || strings.Join(rows[0], ",") != "book,passage,quarter,total_bits,hits,tokens" {
			continue
		}
		final := strings.HasPrefix(name, "test-")
		var sums [4]passageScore
		group := map[string][4]passageScore{}
		var ids []string
		for _, r := range rows[1:] {
			bin := int(scoreValue(t, r[2])) - 1
			x := passageScore{scoreValue(t, r[3]), scoreValue(t, r[4]), scoreValue(t, r[5])}
			if x.tokens != 128 && x.tokens != 256 || bin < 0 || bin >= 4 {
				t.Fatal(path, r)
			}
			sums[bin].add(x)
			if final {
				ids = append(ids, strings.Join(r[:3], ":"))
				a := authors[r[0]]
				if a == "" {
					t.Fatal(r)
				}
				v := group[a]
				v[bin].add(x)
				group[a] = v
			}
		}
		for j, x := range sums {
			b, a := x.stats()
			fmt.Fprintf(&summary, "%s,%d,%.6f,%.5f,%.0f\n", name, j+1, b, a, x.tokens)
		}
		if !final {
			continue
		}
		if ref == nil {
			ref = ids
		} else if !slices.Equal(ref, ids) {
			t.Fatal("unpaired", name)
		}
		var names []string
		for a := range group {
			names = append(names, a)
		}
		slices.Sort(names)
		conditions[name] = map[string]passageScore{}
		for _, author := range names {
			for j, x := range group[author] {
				b, a := x.stats()
				fmt.Fprintf(&byAuthor, "%s,%s,%d,%.6f,%.5f,%.0f\n", name, author, j+1, b, a, x.tokens)
				if j == 3 {
					conditions[name][author] = x
				}
			}
		}
	}
	saveLong(t, "scores.csv", summary.String())
	if len(conditions) == 0 {
		return
	}
	saveLong(t, "authors.csv", byAuthor.String())
	base, after := conditions["test-before"], conditions["test-after"]
	if len(base) < 6 || len(base) != len(after) {
		t.Fatal("need both finalists")
	}
	var names []string
	for name := range base {
		names = append(names, name)
	}
	slices.Sort(names)
	rng := rand.New(rand.NewPCG(20261221, 42))
	var loss, acc []float64
	for range 10000 {
		var b, a passageScore
		for range names {
			key := names[rng.IntN(len(names))]
			b.add(base[key])
			a.add(after[key])
		}
		lb, ab := b.stats()
		la, aa := a.stats()
		loss = append(loss, la-lb)
		acc = append(acc, aa-ab)

	}
	slices.Sort(loss)
	slices.Sort(acc)
	fmt.Printf("paired author bootstrap n=%d: delta bits 95%% [%.5f, %.5f], delta points [%.3f, %.3f]\n", len(names), loss[250], loss[9749], acc[250], acc[9749])
}
