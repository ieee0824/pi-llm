//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	kvRoot      = "build/sarashina/kv2048"
	kvPositions = 2048
	kvLayers    = 24
	kvHeads     = 8
	kvDim       = 80
	kvCal       = 4
	kvFinal     = 16
)

type kvBook struct {
	ID, Title, Author string
	Chars             int
}
type kvText struct {
	Book   kvBook
	Tokens []int
}
type kvPlan struct {
	Name string
	K, V [kvLayers]byte
}

func kvFixed(name string, k, v byte, layers ...int) kvPlan {
	p := kvPlan{Name: name}
	for i := range kvLayers {
		p.K[i], p.V[i] = k, v
	}
	for _, i := range layers {
		p.V[i] = 4
	}
	return p
}
func kvPlans(rank []int) []kvPlan {
	plans := []kvPlan{kvFixed("bf16", 16, 16), kvFixed("k8v8", 8, 8), kvFixed("k8v7", 8, 7), kvFixed("k7v8", 7, 8), kvFixed("k8v4", 8, 4), kvFixed("even8", 8, 8, 1, 4, 7, 10, 13, 16, 19, 22)}
	if rank != nil {
		checkRank := slices.Clone(rank)
		slices.Sort(checkRank)
		require(len(checkRank) == kvLayers, "missing layers")
		for i, l := range checkRank {
			require(i == l, "invalid layer ranking")
		}
		plans = append(plans, kvFixed("sel8", 8, 8, rank[:8]...), kvFixed("sel5", 8, 8, rank[:5]...))
	}
	return plans
}
func kvWidth(b byte) int {
	switch b {
	case 16:
		return 160
	case 4, 7, 8:
		return int(b)*10 + 4
	}
	panic("unknown encoding")
}
func (p kvPlan) bytes() int {
	n := 0
	for i := range kvLayers {
		n += kvPositions * kvHeads * (kvWidth(p.K[i]) + kvWidth(p.V[i]))
	}
	return n
}
func kvRead(file string) []byte {
	b, e := os.ReadFile(file)
	check(e)
	return b
}
func kvSave(file string, b []byte) {
	check(os.MkdirAll(filepath.Dir(file), 0755))
	zeroAsset(filepath.Dir(file), filepath.Base(file), b)
}
func kvJSON(path string, v any) {
	b, e := json.MarshalIndent(v, "", "  ")
	check(e)
	kvSave(kvRoot+"/"+path, append(b, '\n'))
}
func kvIDs(x []int) []byte {
	b := make([]byte, 0, len(x)*4)
	for _, v := range x {
		require(v >= 0 && v < 102400, "invalid ID")
		b = le.AppendUint32(b, uint32(v))
	}
	return b
}

func kvBookText(id string) []rune {
	name := "hundred/books/" + id + ".txt"
	text, err := os.ReadFile("build/" + name)
	if os.IsNotExist(err) {
		text, err = os.ReadFile("build/prepare/" + name)
	}
	check(err)
	return []rune(string(text))
}
func kvSplit(v textModel) []kvText {
	var works []kvBook
	check(json.Unmarshal(kvRead("ja/hundred/manifest.json"), &works))
	chosen := map[string]kvBook{}
	for _, b := range works {
		prev := chosen[b.Author]
		if b.Chars > prev.Chars || b.Chars == prev.Chars && b.ID < prev.ID {
			chosen[b.Author] = b
		}
	}
	var order []kvBook
	for _, b := range chosen {
		order = append(order, b)
	}
	slices.SortFunc(order, func(a, b kvBook) int {
		x, y := sha256.Sum256([]byte(a.ID)), sha256.Sum256([]byte(b.ID))
		return bytes.Compare(x[:], y[:])
	})
	var d []kvText
	seen := map[[32]byte]bool{}
	for _, b := range order {
		raw := kvBookText(b.ID)
		require(len(raw)-strings.Count(string(raw), "\n") == b.Chars, "book %s: character count including line breaks %d, body expected %d", b.ID, len(raw), b.Chars)
		ids := v.text(string(raw[:min(12000, len(raw))]))
		if len(ids) < 128+kvPositions+1 {
			continue
		}
		ids = slices.Clone(ids[128 : 128+kvPositions+1])
		rawIDs := kvIDs(ids)
		var spans [][32]byte
		duplicate := false
		for j := 0; j+64 <= len(ids); j++ {
			sum := sha256.Sum256(rawIDs[j*4 : (j+64)*4])
			if seen[sum] {
				duplicate = true
				break
			}
			spans = append(spans, sum)
		}
		if duplicate {
			continue
		}
		for _, h := range spans {
			seen[h] = true
		}
		d = append(d, kvText{b, ids})
		if len(d) == kvCal+kvFinal {
			break
		}
	}
	require(len(d) > kvCal, "missing test data")
	return d
}

func kvData() []kvText {
	var d []kvText
	check(json.Unmarshal(kvRead(kvRoot+"/data.json"), &d))
	require(len(d) > kvCal, "bad split")
	return d
}
func kvPrep(_ []string) {
	zeroHash(zeroModel, zeroSHA)
	checkZeroInputs()
	a := loadArchive(zeroModel, root, 0)
	defer a.close()
	require(a.w.D == 1280 && a.w.Layers == kvLayers && a.w.KV == kvHeads && a.w.Head == kvDim, "architecture")
	d := kvSplit(newTextModel())
	var manifest strings.Builder
	fmt.Fprintln(&manifest, "part,index,id,title,author,token_offset,tokens,sha256_le32")
	for i, item := range d {
		split, index := "eval", i-kvCal
		if i < kvCal {
			split, index = "cal", i
		}
		fmt.Fprintf(&manifest, "%s,%d,%s,%s,%s,128,%d,%x\n", split, index, item.Book.ID, item.Book.Title, item.Book.Author, len(item.Tokens), sha256.Sum256(kvIDs(item.Tokens)))
	}
	fmt.Print(manifest.String())
	kvJSON("data.json", d)
	kvSave(kvRoot+"/split.csv", []byte(manifest.String()))
	dir := kvRoot + "/assets"
	check(os.MkdirAll(dir, 0755))
	sum := crc32.NewIEEE()
	n, e := io.Copy(sum, io.NewSectionReader(a.w.file, 0, a.bytes))
	check(e)
	require(n == a.bytes && sum.Sum32() == 0x96b9bf49, "invalid image")
	var idx bytes.Buffer
	fmt.Fprintf(&idx, "const MODEL_LEN:usize=%d;\nconst MODEL_CRC:u32=%d;\nconst CTX:usize=%d;\nconst BATCH:usize=%d;\n", n, sum.Sum32(), kvPositions, zeroBatch)
	zeroTokenizer(dir, &idx, newTextModel())
	zeroRopeTable(dir, a.w, kvPositions)
	zeroIndex(&idx, a, false)
	zeroAsset(dir, "index.rs", idx.Bytes())
	fmt.Printf("SFM2 sha=%s bytes=%d crc=%08x\n", zeroSHA, n, sum.Sum32())
}

func init() { actions["kv-prep"] = kvPrep }
