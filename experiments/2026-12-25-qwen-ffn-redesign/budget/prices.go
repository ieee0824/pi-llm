package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// The firmware assigns the two steps of a successful verification to
// pair_us and a failed verification to miss_us. A miss emits one token.
type charge struct {
	singles, failed, passed, slots int
	one, miss, pair                int64
}

func (c charge) n() int { return c.singles + c.failed + 2*c.passed }

func priceTrace(r io.Reader) (charge, int) {
	var c charge
	var answers int
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		if !strings.HasPrefix(sc.Text(), "STATS ") {
			continue
		}
		m := map[string]int64{}
		for _, f := range strings.Fields(sc.Text())[1:] {
			k, v, _ := strings.Cut(f, "=")
			switch k {
			case "tokens", "proposed", "verified", "one_us", "pair_us", "miss_us", "decode_us":
				_, dup := m[k]
				require(!dup, "duplicate counter")
				x, err := strconv.ParseInt(v, 10, 64)
				must(err)
				require(x >= 0, "negative counter")
				m[k] = x
			}
		}
		require(len(m) == 7 && m["one_us"]+m["miss_us"]+m["pair_us"] == m["decode_us"], "incomplete prices")
		n, proposals, hits := int(m["tokens"])-1, int(m["proposed"]), int(m["verified"])
		one, miss := n-proposals-hits, proposals-hits
		require(n > 0 && one >= 0 && miss >= 0, "invalid verification counts")
		require((one == 0) == (m["one_us"] == 0) && (miss == 0) == (m["miss_us"] == 0) && (hits == 0) == (m["pair_us"] == 0), "inconsistent counter")
		c.slots += n / 2 // No pair spans a prompt boundary.
		c.singles += one
		c.failed += miss
		c.passed += hits
		c.one += m["one_us"]
		c.miss += m["miss_us"]
		c.pair += m["pair_us"]
		answers++
	}
	must(sc.Err())
	return c, answers
}

func (c charge) estimates(w io.Writer) {
	require(c.passed > 0 && c.failed > 0 && c.singles > 0, "unobserved price")
	n := c.n()
	one, miss, pair := float64(c.one)/float64(c.singles), float64(c.miss)/float64(c.failed), float64(c.pair)/float64(c.passed)
	save := 2*one - pair
	require(save > 0 && miss > one, "need cheaper pair and more expensive miss")
	need := math.Ceil((float64(n)*one - float64(n)*target*1e3) / save)
	fmt.Fprintln(w, "scenario\tsingle_calls\tmiss_calls\tpair_calls\ttokens\tsingle_ms\tmiss_ms\tpair_ms\ttotal_s\ttok_s\tneed_pairs_no_miss\tbreak_even_probability")
	line := func(name string, misses, hits int) {
		singles := n - 2*hits - misses
		require(hits <= c.slots && singles >= 0, "infeasible case")
		us := float64(singles)*one + float64(misses)*miss + float64(hits)*pair
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\t%.0f\t%.6f\n", name, singles, misses, hits, n, one/1e3, miss/1e3, pair/1e3, us/1e6, float64(n)*1e6/us, need, (miss-one)/(miss-one+save))
	}
	line("measured", c.failed, c.passed)
	line("only_singles", 0, 0)
	line("skip_known_misses", 0, c.passed)
	// Each oracle line uses the pooled measured prices, not a claim
	// about a realizable predictor or the time of a particular prompt.
	line("perfect_at_same_count", 0, min(c.slots, c.passed+c.failed))
	line("perfect_all_possible", 0, c.slots)
}

func readPrices(dir string) charge {
	read := func(name string, expected int) charge {
		f, err := os.Open(filepath.Join(dir, name+".log"))
		must(err)
		defer f.Close()
		c, n := priceTrace(f)
		require(n == expected, "incomplete questions")
		return c
	}
	a, b := read("pair", 2), read("prior", 3)
	c := charge{a.singles + b.singles, a.failed + b.failed, a.passed + b.passed, a.slots + b.slots, a.one + b.one, a.miss + b.miss, a.pair + b.pair}
	require(c.singles == 76 && c.failed == 19 && c.passed == 84 && c.slots == 129, "expected development mix")
	return c
}

func writePrices(w io.Writer, dir string) {
	readPrices(dir).estimates(w)
}
