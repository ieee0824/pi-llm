package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var storyLine = regexp.MustCompile(`(?m)pixel_sequence_test.go:[0-9]+: ([0-9]+) in=([0-9]+) out=([0-9]+) (.+)$`)

type storyMeasurements struct {
	trigrams, octets, marks, unique, badQuote, loops, kanji int
}

func countStory(r []rune) storyMeasurements {
	var m storyMeasurements
	seen3 := map[[3]rune]bool{}
	seen8 := map[[8]rune]bool{}
	letters := map[rune]bool{}
	open := false
	for i, x := range r {
		letters[x] = true
		if x >= '一' && x <= '鿿' {
			m.kanji++
		}
		if x == '。' || x == '？' || x == '！' {
			m.marks++
		}
		if x == '「' || x == '」' {
			if open == (x == '「') {
				m.badQuote++
			}
			open = x == '「'
		}
		if i >= 2 {
			k := [3]rune(r[i-2 : i+1])
			if seen3[k] {
				m.trigrams++
			}
			seen3[k] = true
		}
		if i >= 7 {
			k := [8]rune(r[i-7 : i+1])
			if seen8[k] {
				m.octets++
			}
			seen8[k] = true
		}
		for n := 1; n <= 32 && i+3*n <= len(r); n++ {
			if x != r[i+n] || x != r[i+2*n] {
				continue
			}
			if string(r[i:i+3*n]) == strings.Repeat(string(r[i:i+n]), 3) {
				m.loops++
				break
			}
		}
	}
	m.unique = len(letters)
	return m
}
func TestLongReport(t *testing.T) {
	list := os.Getenv("LONG_REPORT")
	if list == "" {
		t.Skip("LONG_REPORT required")
	}
	t.Chdir("../..")
	var csv strings.Builder
	fmt.Fprintln(&csv, "version,prompt_index,chars,repeated_triples,repeated_octets,terminal_marks,distinct_chars,quote_errors,three_cycles,kanji,first_half_local_triples,second_half_local_triples")
	for _, version := range strings.Split(list, ",") {
		if filepath.Base(version) != version {
			t.Fatal(version)
		}
		raw, e := os.ReadFile("build/long-ja/" + version + "/qemu.log")
		if e != nil {
			t.Fatal(e)
		}
		if !strings.Contains(string(raw), "--- PASS: TestPixelSequence") {
			t.Fatal("incomplete", version)
		}
		lines := storyLine.FindAllStringSubmatch(string(raw), -1)
		if len(lines) == 0 {
			t.Fatal("no outputs", version)
		}
		sum := storyMeasurements{}
		n := 0
		for _, a := range lines {
			count, e := strconv.Atoi(a[3])
			if e != nil {
				t.Fatal(e)
			}
			body := []rune(a[4])
			if len(body) < count {
				t.Fatal("short output")
			}
			r := body[len(body)-count:]
			v := countStory(r)
			sum.trigrams += v.trigrams
			sum.octets += v.octets
			sum.marks += v.marks
			sum.unique += v.unique
			sum.badQuote += v.badQuote
			sum.loops += v.loops
			sum.kanji += v.kanji
			n += count
			first, second := countStory(r[:len(r)/2]), countStory(r[len(r)/2:])
			fmt.Fprintf(&csv, "%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", version, a[1], count, v.trigrams, v.octets, v.marks, v.unique, v.badQuote, v.loops, v.kanji, first.trigrams, second.trigrams)
		}
		fmt.Printf("%s n=%d tri=%.2f oct=%.2f marks=%d distinct=%.1f quote=%d cycle=%d kanji=%.2f\n", version, n, float64(sum.trigrams)*100/float64(n-2*len(lines)), float64(sum.octets)*100/float64(n-7*len(lines)), sum.marks, float64(sum.unique)/float64(len(lines)), sum.badQuote, sum.loops, float64(sum.kanji)*100/float64(n))
	}
	if e := os.WriteFile("build/long-ja/generation.csv", []byte(csv.String()), 0644); e != nil {
		t.Fatal(e)
	}
}

func TestLongPairs(t *testing.T) {
	if os.Getenv("LONG_PAIRS") == "" {
		t.Skip("LONG_PAIRS required")
	}
	t.Chdir("../..")
	words := []string{"庭", "手紙", "汽車", "海", "時計", "橋", "先生", "猫"}
	var csv strings.Builder
	fmt.Fprintln(&csv, "version,seed,prompt,topic,early_mentions,late_mentions,pairs,early_equal,late_equal,max_common_suffix")
	for _, name := range []string{"before", "oldTuned", "newPlain", "after"} {
		var equal, mentions [2]int
		pairs, maxRun, long := 0, 0, 0
		for _, seed := range []string{"42", "77"} {
			data := string(readLong(t, longRoot+name+seed+"/qemu.log"))
			lines := storyLine.FindAllStringSubmatch(data, -1)
			if len(lines) != len(words) || !strings.Contains(data, "--- PASS: TestPixelSequence") {
				t.Fatal(name, seed)
			}
			var earlier [][]rune
			for i, line := range lines {
				s := []rune(line[4])
				if line[3] != "1024" || len(s) <= 1024 || !strings.Contains(string(s[:len(s)-1024]), words[i]) {
					t.Fatal("wrong prompt", line[1])
				}
				r := s[len(s)-1024:]
				var hits [2]int
				maxTail := 0
				for _, other := range earlier {
					pairs++
					for j, c := range r {
						if c == other[j] {
							hits[j/512]++
						}
					}
					run := 0
					for j := len(r) - 1; j >= 0 && r[j] == other[j]; j-- {
						run++
					}
					if run >= 64 {
						long++
					}
					maxTail = max(maxTail, run)
				}
				maxRun = max(maxRun, maxTail)
				fmt.Fprintf(&csv, "%s,%s,%d,%s", name, seed, i, words[i])
				for j := range 2 {
					count := strings.Count(string(r[j*512:(j+1)*512]), words[i])
					if count > 0 {
						mentions[j]++
					}
					equal[j] += hits[j]
					fmt.Fprintf(&csv, ",%d", count)
				}
				fmt.Fprintf(&csv, ",%d,%d,%d,%d\n", len(earlier), hits[0], hits[1], maxTail)
				earlier = append(earlier, r)
			}
		}
		fmt.Printf("%s pairs=%d matches=%.3f/%.3f maxSuffix=%d long=%d mentions=%v\n", name, pairs, 100*float64(equal[0])/float64(pairs*512), 100*float64(equal[1])/float64(pairs*512), maxRun, long, mentions)
	}
	saveLong(t, "pairs.csv", csv.String())
}
