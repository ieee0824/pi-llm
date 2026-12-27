//go:build qwenstudy

package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"unicode"
)

// An offline, non-parametric second source of proposals. This file never
// modifies the main or auxiliary model. Only synthetic answer suffixes are
// eligible. A repeated run of the same transition in one answer counts once.
const lookupMax = 60000
const lookupPath = home + "retrieval.bin"

type lookupEntry struct {
	key                     uint64
	id, width, count, total int
}
type historyKey [8]uint32
type vote struct {
	key       historyKey
	word, doc uint32
}

func historyID(k historyKey) (h uint64, width int) {
	h = 14695981039346656037
	for i, v := range k {
		if v == 0 {
			break
		}
		h = (h ^ uint64(v)) * 1099511628211
		width = i + 1
	}
	return
}
func addDocument(v []vote, ids []int, doc int) []vote {
	for pos, id := range ids {
		if id < 0 || id >= pieces {
			panic("invalid synthetic token")
		}
		var key historyKey
		for j := 0; j < min(8, pos); j++ {
			key[j] = uint32(ids[pos-j-1] + 1)
			if j >= 1 {
				v = append(v, vote{key, uint32(id), uint32(doc)})
			}
		}
	}
	return v
}
func retrieveIndex(v []vote, limit int) []lookupEntry {
	slices.SortFunc(v, func(a, b vote) int {
		if a.key != b.key {
			return slices.Compare(a.key[:], b.key[:])
		}
		if a.word != b.word {
			return cmp.Compare(a.word, b.word)
		}
		return cmp.Compare(a.doc, b.doc)
	})
	v = slices.Compact(v)
	var entries []lookupEntry
	for i := 0; i < len(v); {
		top, support := 0, 0
		j := i
		for j < len(v) && v[i].key == v[j].key {
			end := j + 1
			for end < len(v) && v[j].key == v[end].key && v[j].word == v[end].word {
				end++
			}
			if end-j > support {
				top, support = int(v[j].word), end-j
			}
			j = end
		}
		if support >= 2 && 5*support >= 3*(j-i) {
			h, n := historyID(v[i].key)
			entries = append(entries, lookupEntry{h, top, n, support, j - i})
		}
		i = j
	}
	slices.SortFunc(entries, func(a, b lookupEntry) int {
		if a.count != b.count {
			return cmp.Compare(b.count, a.count)
		}
		if a.total != b.total {
			return cmp.Compare(a.total, b.total)
		}
		if a.width != b.width {
			return cmp.Compare(b.width, a.width)
		}
		return cmp.Compare(a.key, b.key)
	})
	entries = entries[:min(len(entries), limit)]
	slices.SortFunc(entries, func(a, b lookupEntry) int { return cmp.Compare(a.key, b.key) })
	return entries
}
func packLookup(entries []lookupEntry) []byte {
	b := make([]byte, 16*len(entries))
	for i, e := range entries {
		if e.count > e.total || e.count < 2 || e.total >= 65536 || e.id < 0 || e.id >= pieces || e.width < 2 || e.width > 8 || (i > 0 && entries[i-1].key >= e.key) {
			panic("invalid / duplicate retrieval row")
		}
		out := b[16*i:]
		binary.LittleEndian.PutUint64(out, e.key)
		binary.LittleEndian.PutUint32(out[8:], uint32(e.id|e.width<<24))
		binary.LittleEndian.PutUint16(out[12:], uint16(e.count))
		binary.LittleEndian.PutUint16(out[14:], uint16(e.total))
	}
	return b
}
func unpackLookup(b []byte) []lookupEntry {
	if len(b)%16 != 0 || len(b) > 16*lookupMax {
		panic("invalid retrieval index size")
	}
	entries := make([]lookupEntry, len(b)/16)
	for i := range entries {
		a := b[16*i:]
		id := int(binary.LittleEndian.Uint32(a[8:]))
		entries[i] = lookupEntry{binary.LittleEndian.Uint64(a), id & 0xffffff, id >> 24, int(binary.LittleEndian.Uint16(a[12:])), int(binary.LittleEndian.Uint16(a[14:]))}
	}
	if !slices.Equal(packLookup(entries), b) {
		panic("bad retrieval encoding")
	}
	return entries
}
func normalizedLookup(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}
func makeLookup() {
	tok := tokenizer()
	blocked := map[string]bool{}
	for _, path := range []string{previous + "dev.txt", previous + "heldout.txt", "experiments/2026-12-26-qwen-15tps-plan/heldout.txt"} {
		for _, s := range strings.Split(strings.TrimSpace(string(read(path))), "\n") {
			blocked[normalizedLookup(s)] = true
		}
	}
	if len(blocked) != 24 {
		panic("question count")
	}
	var votes []vote
	docs, skip, words := 0, 0, 0
	seen := map[string]bool{}
	type doc struct {
		IDs, Top []int
		Tail     int
	}
	for _, g := range []struct {
		p     []string
		shard func(int) string
		files int
	}{
		{teacherPrompts(), shard, 12}, {morePrompts(), extendedShard, 8}, {broadPrompts(), broadShard, 6},
	} {
		for i := range g.files {
			var set []doc
			load(g.shard(i), &set)
			if len(set) != teacherBatch {
				panic("incomplete teacher shard")
			}
			for j, t := range set {
				question := g.p[i*teacherBatch+j]
				n := len(t.IDs) - t.Tail
				if n <= 0 || t.Tail <= 0 || !slices.Equal(t.IDs[:n], tok.Prompt(question)) || !slices.Equal(t.Top, t.IDs[n:]) || seen[question] {
					panic("wrong teacher data")
				}
				seen[question] = true
				if blocked[normalizedLookup(question)] {
					skip++
					continue
				}
				votes = addDocument(votes, t.Top, docs)
				words += t.Tail
				docs++
			}
		}
	}
	entries := retrieveIndex(votes, lookupMax)
	bytes := packLookup(entries)
	if docs+skip != 1664 || !slices.Equal(entries, unpackLookup(bytes)) {
		panic("training split / index")
	}
	check(os.WriteFile(lookupPath, bytes, 0644))
	fmt.Println("prompts\tkept\texcluded\theld_out\ttokens\ttransitions\tentries\tbytes\tsha256")
	fmt.Printf("%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%x\n", docs+skip, docs, skip, len(blocked), words, len(votes), len(entries), len(bytes), sha256.Sum256(bytes))
}

type lookupRule struct {
	source                     string
	minimum, width, confidence int
	override, mask             bool
}

func (p lookupRule) key() string {
	return fmt.Sprintf("%s-%d-%d-%d-%t-%t", p.source, p.minimum, p.width, p.confidence, p.override, p.mask)
}
func lookups(table []lookupEntry, prefix []int) []lookupEntry {
	var candidates []lookupEntry
	var k historyKey
	for j := 0; j < min(8, len(prefix)); j++ {
		k[j] = uint32(prefix[len(prefix)-1-j] + 1)
		if j == 0 {
			continue
		}
		h, n := historyID(k)
		i, ok := slices.BinarySearchFunc(table, h, func(e lookupEntry, v uint64) int { return cmp.Compare(e.key, v) })
		if ok && table[i].width == n {
			candidates = append(candidates, table[i])
		}
	}
	slices.Reverse(candidates)
	return candidates
}
func retrieve(p lookupRule, matches []lookupEntry, row placed, cost costs, penalty bool) (id int, yes, used bool) {
	base := candidateSetting{cut: .5}
	if p.source == "price" {
		base.cut = 0
	}
	a, ok := chooseProposal(row, base, cost)
	if row.legal && (!ok || p.override && a.logit < 0) {
		for _, v := range matches {
			if v.count < p.minimum || v.width < p.width || 100*v.count < p.confidence*v.total {
				continue
			}
			if p.mask && penalty && repeated(row.prefix, v.id) {
				continue
			}
			return v.id, true, true
		}
	}
	return a.id, ok, false
}
func lookupRows(rows []placed, keys [][]lookupEntry, price [3]costs, p lookupRule, penalty bool) result {
	r := result{n: len(rows)}
	for i := 0; i < len(rows); i++ {
		c := price[min(i/64, 2)]
		id, ok, used := retrieve(p, keys[i], rows[i], c, penalty)
		if !ok {
			r.ms += c.s
			continue
		}
		r.tries++
		if used {
			r.flagged++
		}
		if i+1 < len(rows) && id == rows[i].expect {
			r.hits++
			r.ms += c.p
			if used {
				r.flaghits++
			}
			i++
		} else {
			r.ms += c.m
		}
	}
	return r
}
func paid(r result, overhead float64) float64 { return r.ms + overhead*float64(r.n-r.hits) }

func runLookup(phase, path string, selection []string) {
	selected := map[string]bool{}
	if phase == "check1" {
		if len(selection) != 1 {
			panic("requires dev selection")
		}
		for _, line := range strings.Split(strings.TrimSpace(string(read(selection[0]))), "\n")[1:] {
			a := strings.Fields(line)
			if a[0] == "D" && a[len(a)-1] == "true" {
				selected[a[1]] = true
			}
		}
		if len(selected) != 2 {
			panic("retrieval selection")
		}
	} else if phase != "dev" || len(selection) != 0 {
		panic("unknown retrieval split")
	}
	table := unpackLookup(read(lookupPath))
	net := unpackDraft()
	blob := read("build/qwen/boot/model.sfm")
	w := read(trained + "route.bin")
	set := retrieveFixed(phase)
	fmt.Println("opt\tkey\tsteps\tproposals\thits\tlookup\tlookup_hits\tbase_ms\tfree_ms\tms_0.1\tms_0.5\tsaving_pct\tworst_omit_pct\tvs_current_pct\tproxy_tok_s\tselected")
	for _, setting := range []string{"D", "A"} {
		prices := readCosts(path, setting)
		type e struct {
			rows []placed
			keys [][]lookupEntry
		}
		var all []e
		var baseline float64
		for _, s := range set {
			if !strings.HasSuffix(s.Kind, "-"+setting) {
				continue
			}
			rows := events(s, &net, blob, w)
			keys := make([][]lookupEntry, len(rows))
			for i, r := range rows {
				keys[i] = lookups(table, r.prefix)
			}
			all = append(all, e{rows, keys})
			baseline += assess(rows, prices, candidateSetting{cut: .5}).ms
		}
		for _, source := range []string{"current", "price"} {
			ref := candidateSetting{cut: .5}
			if source == "price" {
				ref.cut = 0
			}
			var base result
			var orig []result
			for _, a := range all {
				r := assess(a.rows, prices, ref)
				orig = append(orig, r)
				base.add(r)
			}
			type score struct {
				rule  lookupRule
				r     result
				worst float64
			}
			var scores []score
			best, minimum := "", math.Inf(1)
			for _, count := range []int{2, 3, 6} {
				for _, width := range []int{2, 3, 5} {
					for _, conf := range []int{60, 80, 100} {
						for _, override := range []bool{false, true} {
							if source == "current" && override {
								continue
							}
							for _, mask := range []bool{false, true} {
								rule := lookupRule{source, count, width, conf, override, mask}
								if (phase == "check1" || setting == "A") && !selected[rule.key()] {
									continue
								}
								var total result
								var parts []result
								for _, a := range all {
									r := lookupRows(a.rows, a.keys, prices, rule, setting == "D")
									parts = append(parts, r)
									total.add(r)
								}
								if total.n != base.n {
									panic("mismatched retrieval positions")
								}
								ms := paid(total, .1)
								worst := math.Inf(1)
								for i, p := range parts {
									worst = min(worst, 100*(1-(ms-paid(p, .1))/(base.ms-orig[i].ms)))
								}
								scores = append(scores, score{rule, total, worst})
								if ms < minimum {
									best, minimum = rule.key(), ms
								}
							}
						}
					}
				}
			}
			if len(scores) == 0 {
				panic("missing retrieval policies")
			}
			if phase == "dev" && setting == "D" {
				selected[best] = true
			}
			for _, r := range scores {
				x := r.r
				ms := paid(x, .1)
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.4f\t%.4f\t%.5f\t%.5f\t%.5f\t%.5f\t%t\n", setting, r.rule.key(), x.n, x.tries, x.hits, x.flagged, x.flaghits, base.ms, x.ms, ms, paid(x, .5), 100*(1-ms/base.ms), r.worst, 100*(1-ms/baseline), 1000*float64(x.n)/ms, selected[r.rule.key()])
			}
		}
	}
}
