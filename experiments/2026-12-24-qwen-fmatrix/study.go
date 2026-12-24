//go:build qwf

// This experiment is compiled with the pinned cmd/qwenpack sources by run.sh.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const baseFile = "build/qwen/boot/model.sfm"
const rootDir = "build/qwen-fmatrix/"
const baseSHA = "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf"
const rowsPerBlock = 2048

func must(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}
func original() []byte {
	b, err := q.CheckFile(baseFile, baseSHA)
	check(err)
	must(len(b) == q.Size && bytes.Equal(b[:q.Header], q.ArchiveHeader()), "unexpected QW41")
	return b
}
func role(t q.Tensor) string {
	if t.Key == q.Emb {
		return "embedding"
	}
	words := strings.Split(t.Key, ".")
	return strings.TrimSuffix(words[len(words)-2], "_proj")
}
func blocks(b []byte, t q.Tensor, f func(row, m, k int, raw, sc []byte)) {
	k := t.Cols
	for row := 0; row < t.Rows; row += rowsPerBlock {
		m := min(rowsPerBlock, t.Rows-row)
		f(row, m, k, b[t.Off+row*k/2:][:m*k/2], b[t.Scales+row*k/q.G*4:][:m*k/q.G*4])
	}
}

// Each VC4 lane stores columns j and j+4 at the same row.
// Row-major signed codes are used by all methods. Negative scales stay intact.
func codes(raw []byte, m, k int) []int8 {
	must(m%16 == 0 && k%q.G == 0 && len(raw) == m*k/2, "bad shape")
	a := make([]int8, m*k)
	p := 0
	for r := 0; r < m; r += 16 {
		for c := 0; c < k; c += 8 {
			for lane := range 16 {
				i := (r+lane)*k + c
				for j := range 4 {
					v := raw[p]
					p++
					a[i+j], a[i+j+4] = int8(v&15)-8, int8(v>>4)-8
				}
			}
		}
	}
	return a
}

func storeCodes(raw []byte, a []int8, m, k int) {
	must(m%16 == 0 && k%q.G == 0 && len(raw) == m*k/2 && len(a) == m*k, "bad store shape")
	for i := 0; i < len(a); i += 8 {
		r, c := i/k, i%k
		pos := r/16*8*k + c*8 + (r%16)*4
		for j := range 4 {
			raw[pos+j] = byte(a[i+j]+8) | byte(a[i+j+4]+8)<<4
		}
	}
}

type counts struct {
	Coeff, Zero, AllZeroRows, SameAsPreviousRows, AllZeroCols int
	Codes                                                     [16]int
	ZerosPerGroup                                             [q.G + 1]int
	ZeroScales, NegativeScales, ScaleBF16, UniqueScales       int
}
type censusRow struct {
	Tensor     string
	Rows, Cols int
	counts
}

func census(b []byte) {
	var list []censusRow
	byRole := map[string]*counts{}
	var total counts
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		key := role(t)
		if byRole[key] == nil {
			byRole[key] = &counts{}
		}
		c := censusRow{Tensor: t.Key, Rows: t.Rows, Cols: t.Cols}
		used := make([]bool, t.Cols)
		uniq := map[uint32]bool{}
		blocks(b, t, func(first, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			x := make([]byte, len(raw))
			storeCodes(x, a, m, k)
			must(bytes.Equal(x, raw), "VC4 mismatch")
			for i := 0; i < len(sc); i += 4 {
				v := q.LE.Uint32(sc[i:])
				uniq[v] = true
				if v&0x7fffffff == 0 {
					c.ZeroScales++
				}
				if v>>31 != 0 {
					c.NegativeScales++
				}
				if v&0xffff == 0 {
					c.ScaleBF16++
				}
			}
			for row := range m {
				zero := 0
				for j := 0; j < k; j += q.G {
					z := 0
					for l, v := range a[row*k+j:][:q.G] {
						c.Codes[int(v)+8]++
						if v == 0 {
							z++
						} else {
							used[j+l] = true
						}
					}
					c.ZerosPerGroup[z]++
					zero += z
				}
				if zero == k {
					c.AllZeroRows++
				}
				c.Zero += zero
				c.Coeff += k
				if row+first > 0 {
					start := (row+first)*k/q.G*4 + t.Scales
					if bytes.Equal(b[start:][:k/q.G*4], b[start-k/q.G*4:start]) {
						prev := row - 1
						same := true
						if prev < 0 {
							x := codes(b[t.Off+(first-16)*k/2:][:16*k/2], 16, k)
							for j, v := range a[:k] {
								if v != x[15*k+j] {
									same = false
									break
								}
							}
						} else {
							for j, v := range a[row*k:][:k] {
								if v != a[prev*k+j] {
									same = false
									break
								}
							}
						}
						if same {
							c.SameAsPreviousRows++
						}
					}
				}
			}
		})
		for _, u := range used {
			if !u {
				c.AllZeroCols++
			}
		}
		c.UniqueScales = len(uniq)
		for _, dst := range []*counts{byRole[key], &total} {
			dst.Coeff += c.Coeff
			dst.Zero += c.Zero
			dst.AllZeroCols += c.AllZeroCols
			dst.AllZeroRows += c.AllZeroRows
			dst.SameAsPreviousRows += c.SameAsPreviousRows
			dst.ScaleBF16 += c.ScaleBF16
			dst.NegativeScales += c.NegativeScales
			dst.ZeroScales += c.ZeroScales
			dst.UniqueScales += c.UniqueScales
			for i, v := range c.Codes {
				dst.Codes[i] += v
			}
			for i, v := range c.ZerosPerGroup {
				dst.ZerosPerGroup[i] += v
			}
		}
		list = append(list, c)
	}
	must(total.Coeff == q.Weights && total.Codes[8] == total.Zero, "incomplete census")
	save("census.json", list)
	byRole["all"] = &total
	save("roles.json", byRole)
	fmt.Printf("SHA %x  %d matrices  %d/%d zeros (%.6f%%)  %d all-zero groups  %d all-zero rows  %d all-zero cols  %d repeat rows\n", sha256.Sum256(b), len(list), total.Zero, total.Coeff, 100*float64(total.Zero)/float64(total.Coeff), total.ZerosPerGroup[32], total.AllZeroRows, total.AllZeroCols, total.SameAsPreviousRows)
	fmt.Println("coefficients -8..7", total.Codes, "zero counts per group", total.ZerosPerGroup)
	fmt.Println("zero,negative,BF16,distinct (sum) scales", total.ZeroScales, total.NegativeScales, total.ScaleBF16, total.UniqueScales)
}
func main() {
	*dest = rootDir
	start := time.Now()
	if len(os.Args) < 2 || os.Args[1] == "help" || os.Args[1] == "--help" {
		fmt.Println("Qwen2.5-Coder 0.5B QW41 / FMatrix  Mac実験用")
		fmt.Println("  study pack compact literal           元のQ4に完全復元できる圧縮")
		fmt.Println("  study control                        倍率をBF16へ丸める追加条件")
		fmt.Println("  study verify INPUT.qfc               展開・ハッシュ検査のみ")
		fmt.Println("  study restore INPUT.qfc OUTPUT.sfm   新規ファイルへ展開")
		fmt.Println("再現手順は experiments/2026-12-24-qwen-fmatrix/README.md を参照してください。")
		return
	}
	if os.Args[1] == "restore" || os.Args[1] == "verify" {
		defer func() {
			if err := recover(); err != nil {
				fmt.Fprintln(os.Stderr, "QFC1 の読み出し失敗", err)
				os.Exit(1)
			}
		}()
	}
	switch os.Args[1] {
	case "pack":
		packMany(os.Args[2:])
	case "verify":
		must(len(os.Args) == 3, "verify INPUT.qfc")
		b, digest := decompressFile(os.Args[2])
		fmt.Printf("archive %s -> model %x (%d B)\n", digest, sha256.Sum256(b), len(b))
	case "restore":
		restore(os.Args[2:])
	case "control":
		packControl()
	case "control-test":
		testControl()
	case "literal":
		literalCounts()
	case "dictionary":
		checkDictionary(original())
	case "corpus":
		corpus()
	case "windows":
		tok, err := q.OpenTokenizer(*source)
		check(err)
		save("windows.json", collection(tok))
	case "precision-size":
		measurePrecision()
	case "precision-test":
		checkPrecision()
	case "precision":
		precisionDev()
	case "scales":
		compareScales(original())
	case "edges":
		rareStats(original())
	case "lock":
		lockPruning()
	case "test":
		checkPruning()
	case "sweep":
		must(len(os.Args) == 3, "sweep NAME")
		sweepSizes(method(os.Args[2]))
	case "dev":
		develop()
	case "census":
		census(original())
	default:
		panic("unknown command")
	}
	fmt.Fprintf(os.Stderr, "%s took %v\n", os.Args[1], time.Since(start))
}
