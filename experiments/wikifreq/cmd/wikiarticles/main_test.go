package main

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/parquet-go/parquet-go"
)

func TestExtractAfterDictionary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ja.parquet")
	// Force a partial batch and include a four-byte ideograph at the
	// truncation boundary. The skipped rows deliberately have no valid ID.
	const skip, after = 20_000, 65
	rows := make([]article, skip+after)
	body := strings.Repeat("あ", 2047) + "𠮷"
	for i := range after {
		rows[skip+i] = article{ID: strconv.Itoa(100 + i), Text: "短い本文\n"}
	}
	rows[skip].Text = body + "次の字"
	if err := parquet.WriteFile(path, rows); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := run(path, &b); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&b)
	var pair [2]string
	for i := range after {
		want := rows[skip+i].Text
		if i == 0 {
			want = body
		}
		if err := dec.Decode(&pair); err != nil || pair != [2]string{rows[skip+i].ID, want} {
			t.Fatalf("article %d: ID %q, length %d, error %v", i, pair[0], len([]rune(pair[1])), err)
		}
	}
	if err := dec.Decode(&pair); err != io.EOF {
		t.Fatal("unexpected trailing data", err)
	}
}
