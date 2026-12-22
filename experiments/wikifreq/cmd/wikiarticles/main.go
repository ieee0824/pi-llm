// Command wikiarticles extracts the beginning of each article, with page
// IDs for article-level splitting. No morphological segmentation is used.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"unicode/utf8"

	"github.com/parquet-go/parquet-go"
)

type article struct {
	ID   string `parquet:"id"`
	Text string `parquet:"text"`
}

func run(name string, out io.Writer) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	r := parquet.NewGenericReader[article](f)
	defer r.Close()
	// The first 20,000 records supplied the previous compression experiment.
	const skipped = 20000
	if err := r.SeekToRow(skipped); err != nil {
		return err
	}
	buf := bufio.NewWriter(out)
	enc := json.NewEncoder(buf)
	batch := make([]article, 64)
	count := 0
	for {
		n, err := r.Read(batch)
		for _, a := range batch[:n] {
			if _, err := strconv.ParseUint(a.ID, 10, 64); err != nil {
				return err
			}
			if !utf8.ValidString(a.Text) {
				return fmt.Errorf("page %s: invalid text", a.ID)
			}
			text := a.Text
			i := 0
			for j := range text {
				if i == 2048 {
					text = text[:j]
					break
				}
				i++
			}
			if err := enc.Encode([2]string{a.ID, text}); err != nil {
				return err
			}
			count++
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if int64(count+skipped) != r.NumRows() {
		return fmt.Errorf("article count mismatch")
	}
	fmt.Fprintln(os.Stderr, "read", r.NumRows(), "skipped", skipped, "written", count)
	return buf.Flush()
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: wikiarticles <Japanese Wikipedia parquet file>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
