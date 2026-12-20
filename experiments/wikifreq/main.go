// Read the text column, then tokenize short UTF-8 lines with the local MeCab.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/parquet-go/parquet-go"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: wikifreq <Japanese Wikipedia parquet file>")
		os.Exit(2)
	}
	f, err := os.Open(os.Args[1])
	check(err)
	defer f.Close()
	r := parquet.NewGenericReader[struct {
		Text string `parquet:"text"`
	}](f)
	defer r.Close()
	cmd := exec.Command("mecab", "-Owakati", "-b", "65536")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	check(err)
	out, err := cmd.StdoutPipe()
	check(err)
	check(cmd.Start())
	done := make(chan bool)
	counts := map[string]int{}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 65536), 1<<20)
		for sc.Scan() {
			for _, s := range strings.Fields(sc.Text()) {
				counts[s]++
			}
		}
		check(sc.Err())
		close(done)
	}()
	w := bufio.NewWriter(in)
	rows := make([]struct {
		Text string `parquet:"text"`
	}, 100)
	total := 0
	for total < 20000 {
		n, e := r.Read(rows)
		for _, row := range rows[:n] {
			for _, s := range strings.Split(row.Text, "\n") {
				for len(s) > 0 {
					l := min(8000, len(s))
					for l < len(s) && !utf8.RuneStart(s[l]) {
						l--
					}
					fmt.Fprintln(w, s[:l])
					s = s[l:]
				}
			}
		}
		total += n
		if e == io.EOF {
			break
		}
		check(e)
	}
	check(w.Flush())
	check(in.Close())
	<-done
	check(cmd.Wait())
	var words []string
	tokens := 0
	for s, n := range counts {
		words = append(words, s)
		tokens += n
	}
	sort.Slice(words, func(i, j int) bool {
		a, b := words[i], words[j]
		if counts[a] == counts[b] {
			return a < b
		}
		return counts[a] > counts[b]
	})
	fmt.Fprintln(os.Stderr, total, tokens, len(words))
	o := bufio.NewWriter(os.Stdout)
	for _, s := range words {
		fmt.Fprintf(o, "%d\t%s\n", counts[s], s)
	}
	check(o.Flush())
}
