//go:build sarafm

package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
)

const repeatData = "build/sarashina/repeat-20261223"

// Score the same continuation at every position. The terminal row is
// separate, because it measures the probability of EOS *after* the target.
func scoreParagraph(w *weights, prefix, target []int) (int, float64, float64, float64) {
	require(len(prefix) > 0 && len(prefix)+len(target) <= 1024, "outside stock context")
	seq := append(slices.Clone(prefix), target...)
	x := kvHidden(w, kvFixed("bf16", 16, 16), seq)
	logits := kvLogits(w, x[(len(prefix)-1)*w.D:])
	require(len(logits) == (len(target)+1)*w.V, "unexpected output size")
	same := 0
	var nll, entropy float64
	for i, y := range target {
		row := logits[i*w.V : (i+1)*w.V]
		best, z := normalize(row)
		if best == y {
			same++
		}
		nll += z - float64(row[y])
		for _, u := range row {
			cost := z - float64(u)
			entropy += math.Exp(-cost) * cost / math.Ln2
		}
	}
	last := logits[len(target)*w.V:]
	_, z := normalize(last)
	eos := math.Exp(float64(last[2]) - z)
	n := float64(len(target))
	require(eos >= 0 && eos <= 1 && nll >= 0 && entropy >= 0, "invalid scores")
	return same, nll / n, entropy / n, eos
}

func TestHistoryMatch(t *testing.T) {
	base := os.Getenv("PI_LLM_ROOT")
	if base == "" {
		t.Skip("set PI_LLM_ROOT to the pi-llm repository")
	}
	t.Chdir(base)
	raw := kvRead(repeatData + "/paragraphs.txt")
	require(fmt.Sprintf("%x", sha256.Sum256(raw)) == "2c952e1a30b41e54508d61d692f25f2b82ff900a76a51c15295801a5187212c6", "different reply")
	rows := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	v := newTextModel()
	q := promptIDs(v, "リーマン予想について考えて")
	target := v.text(rows[7])
	require(len(target) == 53 && len(q) == 7 && rows[7] == rows[8] && rows[8] == rows[9], "different text")
	books := kvData()
	kvCheckSplit(books)
	blocks := map[rune][]int{'A': target, 'B': books[0].Tokens[:len(target)], 'C': books[1].Tokens[:len(target)]}
	for key, block := range blocks {
		require(!strings.Contains(v.decoded(block), "�"), "invalid boundary in %c", key)
	}
	short := append(slices.Clone(q), v.text("\n\n")...)
	full := append(slices.Clone(short), v.text(strings.Join(rows[:7], "\n\n\n")+"\n\n\n")...)
	sep := v.text("\n\n\n")
	require(len(full) == 477 && len(short) == 9 && len(sep) == 3, "unexpected length")
	var conditions []struct {
		name, order string
		prefix      []int
	}
	for _, length := range []string{"full", "short"} {
		p := full
		orders := []string{"", "A", "BC", "AC", "BA", "AA"}
		if length == "short" {
			p, orders = short, orders[2:]
		}
		for _, order := range orders {
			prefix := slices.Clone(p)
			for _, b := range order {
				prefix = append(prefix, blocks[b]...)
				prefix = append(prefix, sep...)
			}
			require(len(prefix) == len(p)+56*len(order), "unaligned prefix")
			if length == "full" && (order == "" || order == "A" || order == "AA") {
				expected := v.text("\n\n" + strings.Join(rows[:8+len(order)], "\n\n\n"))
				require(slices.Equal(append(slices.Clone(prefix[len(q):]), target...), expected), "transcript mismatch")
			}
			conditions = append(conditions, struct {
				name, order string
				prefix      []int
			}{length, order, prefix})
		}
	}
	w := kvWeights()
	var summary kvTable
	summary.row("history", "slots", "prefix_ids", "target_ids", "top1_same", "mean_nll_nats", "entropy_bits", "p_eos_after", "prefix_sha256_le32")
	for _, c := range conditions {
		same, nll, h, eos := scoreParagraph(w, c.prefix, target)
		summary.row(c.name, c.order, len(c.prefix), len(target), same, nll, h, eos, fmt.Sprintf("%x", sha256.Sum256(kvIDs(c.prefix))))
		t.Logf("%s %s prefix=%d match=%d/53 mean_nll=%.5f H=%.4f pEOS=%.5g", c.name, c.order, len(c.prefix), same, nll, h, eos)
	}
	kvSave(repeatData+"/history.csv", summary.Bytes())
	scoreOrder(t, w, v, short, full, sep, target)
}

// Keep both sentences intact, including punctuation. The multiset of
// tokens and the number of positions are identical for each ordering.
func scoreOrder(t *testing.T, w *weights, v textModel, short, full, sep, target []int) {
	s, two, ok := strings.Cut(v.decoded(target), "。")
	require(ok && strings.Count(two, "。") == 1 && strings.HasSuffix(two, "。"), "expected two sentences")
	swapped := v.text(two + s + "。")
	a, r := slices.Clone(target), slices.Clone(swapped)
	slices.Sort(a)
	slices.Sort(r)
	require(slices.Equal(a, r) && !slices.Equal(target, swapped), "inconsistent token multiset")
	cases := map[rune][]int{'A': target, 'R': swapped}
	var summary kvTable
	summary.row("history", "slots", "prefix_ids", "order", "target_ids", "top1_same", "mean_nll_nats", "entropy_bits", "p_eos_after", "prefix_sha256_le32")
	for _, base := range []string{"full", "short"} {
		first := full
		if base == "short" {
			first = short
		}
		for _, order := range []string{"RR", "AR", "RA", "AA"} {
			prefix := slices.Clone(first)
			for _, b := range order {
				prefix = append(prefix, cases[b]...)
				prefix = append(prefix, sep...)
			}
			require(len(prefix) == len(first)+112, "prefix size")
			for _, candidate := range "AR" {
				ids := cases[candidate]
				same, nll, h, eos := scoreParagraph(w, prefix, ids)
				summary.row(base, order, len(prefix), string(candidate), len(ids), same, nll, h, eos, fmt.Sprintf("%x", sha256.Sum256(kvIDs(prefix))))
				t.Logf("%s %s to %c same=%d/53 NLL=%.6f", base, order, candidate, same, nll)
			}
		}
	}
	kvSave(repeatData+"/order.csv", summary.Bytes())
}
