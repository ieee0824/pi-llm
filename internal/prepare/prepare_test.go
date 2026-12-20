package prepare

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

func TestQuantization(t *testing.T) {
	b := matrix(nil, []float32{-127, -2.5, -1.5, 0, 1.5, 2.5, 127, 0, 0, 0, 0, 0, 0, 0}, 7)
	if !bytes.Equal(b[:14], []byte{129, 254, 254, 0, 2, 2, 127, 0, 0, 0, 0, 0, 0, 0}) || len(b) != 22 || le.Uint32(b[14:]) != math.Float32bits(1) || le.Uint32(b[18:]) != math.Float32bits(float32(1e-9)/127) {
		t.Fatalf("wrong row scales or rounding: %x", b)
	}
	for name, want := range map[string]int{"ja": 1048064, "wm": 1073616, "ten": 10185040, "hundred": 101205328, "merged": 45781328} {
		n := 0
		for _, f := range models[name].fields() {
			if f.quant {
				n += f.size() + 4*f.shape[0]
			} else {
				n += 4 * f.size()
			}
		}
		if n != want {
			t.Errorf("%s: %d bytes, want %d", name, n, want)
		}
	}
}

func TestFold(t *testing.T) {
	got := fold([]float32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 5, 2)
	if !slices.Equal(got, []float32{9, 6, 24, 16}) {
		t.Fatal(got)
	}
}

func TestCleanBook(t *testing.T) {
	raw, e := japanese.ShiftJIS.NewEncoder().Bytes([]byte("題名\r\n----------\nルビの説明\n----------\n　｜太郎《たろう》 は※［＃注］帰る。\n二字\n底本：本\n削除する"))
	if e != nil {
		t.Fatal(e)
	}
	got, e := clean(raw)
	if e != nil || got != "太郎は帰る。" {
		t.Fatal(got, e)
	}
}

func TestInvalidInput(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, b := range [][]byte{nil, le.AppendUint64(nil, ^uint64(0)), append(le.AppendUint64(nil, 2), '{', '}')} {
		if e := os.WriteFile("bad", b, 0600); e != nil {
			t.Fatal(e)
		}
		if e := quantize("wm", "bad"); e == nil {
			t.Fatal("accepted bad header")
		}
	}
	if _, e := os.Stat(root + "wm/weights.bin"); !os.IsNotExist(e) {
		t.Fatal("unexpected output")
	}
	if _, e := archive(book{ID: "../outside"}, false); e == nil {
		t.Fatal("accepted invalid book ID")
	}
}

func load(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestPublishedData(t *testing.T) {
	if testing.Short() {
		t.Skip("corpus rebuild")
	}
	ja, e := filepath.Abs("../../ja")
	if e != nil {
		t.Fatal(e)
	}
	t.Chdir(t.TempDir())
	if e = os.Symlink(ja, "ja"); e != nil {
		t.Fatal(e)
	}
	for _, task := range []string{"exercises", "corpus"} {
		if e = Run([]string{task}); e != nil {
			t.Fatal(e)
		}
	}
	for _, path := range []string{"wm/vocab.txt", "wm/validation.u16", "ten/validation.u16", "ja/vocab.txt"} {
		src := "ja/" + path
		if path == "ja/vocab.txt" {
			src = path
		}
		if !bytes.Equal(load(t, root+path), load(t, src)) {
			t.Errorf("mismatch: %s", path)
		}
	}
	var a, b []string
	if json.Unmarshal(load(t, root+"ten/tokens.json"), &a) != nil || json.Unmarshal(load(t, "ja/ten/tokens.json"), &b) != nil || !slices.Equal(a, b) {
		t.Fatal("10M vocabulary mismatch")
	}
	for _, part := range []string{"identity/identity", "kin/train", "kin/test", "mix4/test", "phrase/test"} {
		src := part
		if part == "phrase/test" {
			src = "phrase/generated_41"
		}
		actual := bytes.Split(bytes.TrimSpace(load(t, root+part+".jsonl")), []byte("\n"))
		expected := bytes.Split(bytes.TrimSpace(load(t, "ja/"+src+".jsonl")), []byte("\n"))
		if len(actual) != len(expected) {
			t.Fatalf("%s: row count", part)
		}
		for i, line := range actual {
			var got, want record
			if json.Unmarshal(line, &got) != nil || json.Unmarshal(expected[i], &want) != nil {
				t.Fatal("bad JSONL")
			}
			if part == "phrase/test" {
				want = record{"prompt": want["prompt"], "answer": want["answer"]}
				delete(got, "roles")
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: row %d differs", part, i)
			}
		}
	}
}

func TestNgramBackoff(t *testing.T) {
	// The two candidates appear equally often after 4. Backoff must prefer 3
	// because it is more frequent overall, even in an unseen longer context.
	q := query{[]int{1, 7, 4}, 3, 5}
	rows := [][]int{{1, 4, 3, 0, 5}, {1, 4, 5}, {1, 3, 0}}
	m, err := fitNgram(rows, map[string][]query{"pair": {q}})
	if err != nil {
		t.Fatal(err)
	}
	if m.total != 5 || m.unigram[5] != 1 {
		t.Fatalf("padding leaked into counts: %d", m.total)
	}
	den := 5 + .1*8192
	want := math.Log((1 + 2*2.1/den) / (1 + 2*1.1/den))
	for i, v := range m.score(q, nil) {
		if math.Abs(v.(float64)-want) > 1e-12 {
			t.Errorf("order %d: %v", i, v)
		}
	}
	q.z = 0
	for _, v := range m.score(q, map[history]int{}) {
		if v.([2]any)[1] != 1 {
			t.Fatalf("unexpected prediction: %v", v)
		}
	}
}
