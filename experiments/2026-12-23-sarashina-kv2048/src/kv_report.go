//go:build sarafm

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strconv"
	"strings"
)

type kvMeasures struct {
	n, hit, same, got, lost int
	loss                    float64
}

func (m *kvMeasures) add(x kvMeasures) {
	m.n += x.n
	m.hit += x.hit
	m.same += x.same
	m.loss += x.loss
	m.got += x.got
	m.lost += x.lost
}
func (m kvMeasures) mean() float64    { return m.loss / float64(m.n) }
func (m kvMeasures) pc(x int) float64 { return 100 * float64(x) / float64(m.n) }
func (m kvMeasures) acc() float64     { return m.pc(m.hit) }

func kvMeasure(row, ref []kvPoint) kvMeasures {
	require(len(row) > 0 && len(row) == len(ref), "unequal observations")
	a := kvMeasures{n: len(row)}
	for i, p := range row {
		r := ref[i]
		require(p.Target == r.Target && p.NLL >= 0 && p.NLL < 1e6 && p.Best >= 0 && p.Best < 102400, "invalid row at %d", i)
		a.loss += p.NLL
		if p.Best == p.Target {
			a.hit++
		}
		if p.Best == r.Best {
			a.same++
		} else if p.Best == p.Target {
			a.got++
		} else if r.Best == r.Target {
			a.lost++
		}
	}
	return a
}

type kvDelta struct{ nll, acc float64 }

func kvBoot(delta []kvDelta) (kvDelta, kvDelta) {
	n := len(delta)
	require(n > 1, "cannot bootstrap one author")
	const draws = 10000
	loss := make([]float64, draws)
	acc := make([]float64, draws)
	rng := rand.New(rand.NewSource(42))
	for i := range draws {
		for range n {
			a := delta[rng.Intn(n)]
			loss[i] += a.nll / float64(n)
			acc[i] += a.acc / float64(n)
		}
	}
	slices.Sort(loss)
	slices.Sort(acc)
	return kvDelta{loss[249], acc[249]}, kvDelta{loss[9749], acc[9749]}
}

type kvTable struct{ bytes.Buffer }

func (t *kvTable) row(items ...any) {
	var v []string
	for _, x := range items {
		switch s := x.(type) {
		case nil:
			// One work has no between-work interval. Leave the numeric
			// field empty so a missing bound cannot be mistaken for zero.
			v = append(v, "")
		case float64:
			v = append(v, strconv.FormatFloat(s, 'f', 10, 64))
		default:
			v = append(v, fmt.Sprint(s))
		}
	}
	w := csv.NewWriter(&t.Buffer)
	check(w.Write(v))
	w.Flush()
	check(w.Error())
}
func (t *kvTable) file(label string) {
	kvSave(kvRoot+"/results/"+label+".csv", t.Bytes())
}

type kvSlice struct {
	label       string
	first, last int
}

var kvSegments = []kvSlice{
	{"late", 1025, 2048}, {"early", 1, 1024}, {"all", 1, 2048}, {"last256", 1793, 2048}, {"last1", 2048, 2048},
}

type kvRows map[string][][]kvPoint

func kvJSONRows(path string, ids []int) []kvPoint {
	var z []kvPoint
	check(json.Unmarshal(kvRead(kvRoot+"/"+path+".json"), &z))
	require(len(z) == len(ids), "point count %s", path)
	for i, x := range z {
		require(x.Target == ids[i], "shifted targets in %s", path)
	}
	return z
}

// Re-read every line rather than trusting the summary written at run time.
func kvGuestRows(prefix string, p kvPlan, ids []int, meta *kvTable) []kvPoint {
	path := kvRoot + "/qemu/" + prefix + "-" + p.Name
	input := kvRequest(p, ids)
	require(bytes.Equal(kvRead(path+".bin"), input), "wrong input %s", path)
	log := kvRead(path + ".log")
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	n := len(ids) - 1
	kernel := fmt.Sprintf("%x", sha256.Sum256(kvRead(kvRoot+"/kernel.img")))
	sig := fmt.Sprintf(" model=%s kernel=%s input=%x", zeroSHA, kernel, sha256.Sum256(input))
	require(len(lines) > 8 && strings.HasPrefix(lines[0], "START ") && strings.HasSuffix(lines[0], sig), "log signature %s", prefix)
	layout := fmt.Sprintf("KV01 tag=%08x n=%d ctx=2048 batch=16 kv=%d meta=384 ", le.Uint32(input[12:]), n, p.bytes())
	require(strings.HasPrefix(lines[1], layout) && lines[2] == "CRC 96b9bf49", "unexpected guest header")
	require(slices.Equal(lines[3:7], []string{"LAYER 6", "LAYER 12", "LAYER 18", "LAYER 24"}), "incomplete first pass")
	require(lines[len(lines)-1] == fmt.Sprintf("DONE n=%d guards=ok", n), "guest incomplete")
	var rows []kvPoint
	last, elapsed := 0, 0.
	for _, line := range lines[7 : len(lines)-1] {
		switch {
		case strings.HasPrefix(line, "P "):
			pos := len(rows) + 1
			require(pos <= n, "extra guest rows")
			rows = append(rows, kvGuestPoint(line, pos, ids[pos]))
		case strings.HasPrefix(line, "TIME "):
			var pos int
			var stamp float64
			_, e := fmt.Sscanf(line, "TIME %d %f", &pos, &stamp)
			check(e)
			require(pos == len(rows) && pos == min(n, last+16) && stamp > elapsed, "bad time marker")
			last, elapsed = pos, stamp
		default:
			panic("unknown trace event " + line)
		}
	}
	require(len(rows) == n && last == n, "missing rows")
	require(slices.Equal(rows, kvJSONRows("qemu/"+prefix+"-"+p.Name, ids[1:])), "trace/capture mismatch %s", path)
	meta.row(prefix, p.Name, p.bytes(), 384, p.bytes()+384, (60<<20)-p.bytes()-384, n, "ok", elapsed, kernel, fmt.Sprintf("%x", sha256.Sum256(input)), fmt.Sprintf("%x", sha256.Sum256(log)))
	return rows
}
func kvRange(a []kvPoint, r kvSlice) []kvPoint {
	offset := kvPositions - len(a)
	require(r.first >= offset+1 && r.last <= kvPositions && r.last >= r.first, "invalid interval")
	return a[r.first-1-offset : r.last-offset]
}
func kvPair(table *kvTable, backend string, r kvSlice, p kvPlan, ref string, z kvRows) {
	x, y := z[p.Name], z[ref]
	require(len(x) == len(y) && len(x) > 0, "missing pair")
	var a, b kvMeasures
	var diffs []kvDelta
	wins := 0
	for i := range x {
		row, base := kvRange(x[i], r), kvRange(y[i], r)
		v, u := kvMeasure(row, base), kvMeasure(base, base)
		diffs = append(diffs, kvDelta{v.mean() - u.mean(), v.acc() - u.acc()})
		if v.loss < u.loss {
			wins++
		}
		a.add(v)
		b.add(u)
	}
	require(a.got-a.lost == a.hit-b.hit, "accuracy inconsistency")
	var nlo, nhi, alo, ahi, plo, phi any
	if len(x) > 1 {
		lo, hi := kvBoot(diffs)
		nlo, nhi, alo, ahi = lo.nll, hi.nll, lo.acc, hi.acc
		plo, phi = 100*math.Expm1(lo.nll), 100*math.Expm1(hi.nll)
	}
	kv := p.bytes()
	if p.Name == "reset1024" {
		kv /= 2
	}
	delta := a.mean() - b.mean()
	table.row(backend, r.label, p.Name, ref, kv, len(x), a.n, a.mean(), delta, nlo, nhi, math.Exp(a.mean()), 100*math.Expm1(delta), plo, phi, a.hit, a.acc(), a.acc()-b.acc(), alo, ahi, a.same, a.pc(a.same), a.got, a.lost, wins)
	if r.label == "late" && ref == "bf16" {
		fmt.Printf("%-6s %-10s n=%d NLL %.6f PPL %.3f (%+.3f%%) hit %d (%.3f%%) Δ%+.3f pp agreement %.3f%%\n", backend, p.Name, a.n, a.mean(), math.Exp(a.mean()), 100*math.Expm1(delta), a.hit, a.acc(), a.acc()-b.acc(), a.pc(a.same))
	}
}
func kvTables(backend string, plans []kvPlan, d []kvText, z kvRows) {
	var summary, blocks, work kvTable
	summary.row("backend", "range", "plan", "ref", "kv_payload_bytes", "works", "tokens", "nll", "delta_nll", "delta_nll_lo", "delta_nll_hi", "ppl", "delta_ppl_pct", "delta_ppl_lo", "delta_ppl_hi", "correct", "accuracy_pct", "delta_pp", "delta_pp_lo", "delta_pp_hi", "same_top1", "agreement_pct", "gained", "lost", "nll_wins")
	blocks.row("backend", "work", "plan", "first", "last", "tokens", "nll_sum", "correct", "agree_bf16", "gained", "lost")
	work.row("backend", "work", "plan", "segment", "n", "nll", "delta_nll", "ppl_change_pct", "correct", "delta_pp", "agree_bf16", "gained", "lost")
	for _, p := range plans {
		for i, book := range d {
			y, x := z["bf16"][i], z[p.Name][i]
			for first := kvPositions - len(x) + 1; first <= kvPositions; first += 256 {
				r := kvSlice{"block", first, first + 255}
				v := kvMeasure(kvRange(x, r), kvRange(y, r))
				blocks.row(backend, book.Book.ID, p.Name, first, r.last, v.n, v.loss, v.hit, v.same, v.got, v.lost)
			}
			for _, r := range kvSegments {
				if r.first <= kvPositions-len(x) {
					continue
				}
				base := kvRange(y, r)
				v, u := kvMeasure(kvRange(x, r), base), kvMeasure(base, base)
				work.row(backend, book.Book.ID, p.Name, r.label, v.n, v.mean(), v.mean()-u.mean(), 100*math.Expm1(v.mean()-u.mean()), v.hit, v.acc()-u.acc(), v.same, v.got, v.lost)
			}
		}
		for _, r := range kvSegments {
			if r.first <= kvPositions-len(z[p.Name][0]) {
				continue
			}
			kvPair(&summary, backend, r, p, "bf16", z)
		}
		switch p.Name {
		case "sel8":
			for _, ref := range []string{"k8v4", "even8"} {
				kvPair(&summary, backend, kvSegments[0], p, ref, z)
			}
		case "k8v7":
			kvPair(&summary, backend, kvSegments[0], p, "k7v8", z)
			kvPair(&summary, backend, kvSegments[0], p, "sel8", z)
		}
		// Exploratory paired comparisons with the truncated reference.
		if p.Name != "reset1024" && z["reset1024"] != nil {
			for _, r := range kvSegments {
				if r.label == "late" || r.label == "last256" {
					kvPair(&summary, backend, r, p, "reset1024", z)
				}
			}
		}
	}
	summary.file(backend + "-summary")
	blocks.file(backend + "-blocks")
	work.file(backend + "-works")
}
func kvAgreement(t *kvTable, work, plan string, m, q []kvPoint) {
	require(len(m) == len(q) && len(m) > 0, "cross-run shapes")
	a, b := kvMeasure(m, q), kvMeasure(q, q)
	var sum, maxAbs float64
	for i := range m {
		abs := math.Abs(m[i].NLL - q[i].NLL)
		sum += abs
		maxAbs = max(maxAbs, abs)
	}
	t.row(work, plan, a.n, a.same, a.pc(a.same), a.hit, b.hit, a.mean(), b.mean(), sum/float64(a.n), maxAbs)
}
func kvReport(args []string) {
	require(len(args) == 1 && (args[0] == "mac" || args[0] == "all"), "kv-report mac|all")
	data := kvData()
	d := data[kvCal:]
	rank := kvRank()
	plans := kvPlans(rank)
	kvCheckSplit(data)
	kvCheckCal(data, rank)
	hostPlans := append(slices.Clone(plans), kvFixed("reset1024", 16, 16))
	mac := kvRows{}
	for _, p := range hostPlans {
		for _, item := range d {
			ids := item.Tokens[1:]
			if p.Name == "reset1024" {
				ids = ids[1024:]
			}
			mac[p.Name] = append(mac[p.Name], kvJSONRows("mac/"+item.Book.ID+"-"+p.Name, ids))
		}
	}
	kvTables("mac", hostPlans, d, mac)
	if args[0] == "mac" {
		return
	}
	var meta, agreement kvTable
	meta.row("input", "plan", "kv_payload", "kv_meta", "kv_total", "bytes_spare", "positions", "guards", "qemu_seconds", "kernel_sha256", "request_sha256", "trace_sha256")
	agreement.row("work", "plan", "n", "top1_match", "agreement_pct", "mac_correct", "qemu_correct", "mac_nll", "qemu_nll", "mean_abs_nll_diff", "max_abs_nll_diff")
	cal := data[0].Tokens[:17]
	qcheck := kvGuestRows("cal0-0016", kvPlanByName("k8v7"), cal, &meta)
	kvAgreement(&agreement, "cal0", "k8v7", kvJSONRows("check/k8v7", cal[1:]), qcheck)
	arm := kvRows{}
	for _, p := range plans {
		row := kvGuestRows("eval0-2048", p, d[0].Tokens, &meta)
		arm[p.Name] = [][]kvPoint{row}
		kvAgreement(&agreement, d[0].Book.ID, p.Name, mac[p.Name][0], row)
	}
	kvTables("qemu", plans, d[:1], arm)
	meta.file("qemu-manifest")
	agreement.file("backend-check")
}
func init() { actions["kv-report"] = kvReport }
