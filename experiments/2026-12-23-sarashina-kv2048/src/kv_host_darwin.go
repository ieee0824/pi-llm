//go:build sarafm

package main

/*
#cgo CFLAGS: -DACCELERATE_NEW_LAPACK
#cgo LDFLAGS: -framework Accelerate
#include <Accelerate/Accelerate.h>
*/
import "C"
import (
	"fmt"
	"math"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

// Emulate the numerical values stored on ARM. Mac-only buffers are
// dequantized so SGEMM can evaluate a full sequence layer by layer.
// The guest independently packs, stores and reads the actual codes.
func kvRound(x []float32, b byte) {
	require(len(x)%kvDim == 0, "incomplete KV vector")
	for i, val := range x {
		x[i] = bf(asBF16(val))
	}
	if b == 16 {
		return
	}
	limit := int32(1)<<(b-1) - 1
	for j := 0; j < len(x); j += kvDim {
		part := x[j : j+kvDim]
		peak := float32(0)
		for _, v := range part {
			peak = max(peak, v, -v)
		}
		if peak == 0 {
			continue
		}
		scale := peak / float32(limit)
		for i, x := range part {
			r := x / scale
			if r < 0 {
				r -= 0.5
			} else {
				r += 0.5
			}
			part[i] = float32(min(limit, max(-limit, int32(r)))) * scale
		}
	}
}

func kvAttn(a architecture, kBits, vBits byte, q, k, v []float32) []float32 {
	n := len(q) / a.D
	require(n >= 1 && n <= kvPositions && a.Head == kvDim && a.KV == kvHeads, "attention shape")
	a.rotate(q, a.H, n)
	a.rotate(k, a.KV, n)
	kvRound(k, kBits)
	kvRound(v, vBits)
	y := make([]float32, len(q))
	const tileSize = 128
	width := a.KV * a.Head
	scores := make([]float32, min(tileSize, n)*n)
	for first := 0; first < n; first += tileSize {
		end := min(n, first+tileSize)
		span := end - first
		for h := 0; h < a.H; h++ {
			qo := first*a.D + h*a.Head
			ko := (h / (a.H / a.KV)) * a.Head
			C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasTrans, C.int(span), C.int(end), C.int(a.Head),
				C.float(1/math.Sqrt(float64(a.Head))), ptr(q[qo:]), C.int(a.D), ptr(k[ko:]), C.int(width), 0, ptr(scores), C.int(end))
			for i := 0; i < span; i++ {
				row := scores[i*end : (i+1)*end]
				count := first + i + 1
				live := row[:count]
				peak := live[0]
				for _, x := range live {
					peak = max(peak, x)
				}
				for j := range live {
					live[j] -= peak
				}
				size := C.int(count)
				C.vvexpf(ptr(live), ptr(live), &size)
				den := 0.
				for _, x := range live {
					den += float64(x)
				}
				for j := range live {
					live[j] /= float32(den)
				}
				clear(row[count:])
			}
			C.cblas_sgemm(C.CblasRowMajor, C.CblasNoTrans, C.CblasNoTrans, C.int(span), C.int(a.Head), C.int(end),
				1, ptr(scores), C.int(end), ptr(v[ko:]), C.int(width), 0, ptr(y[qo:]), C.int(a.D))
		}
	}
	return y
}

func kvBlock(w *weights, p kvPlan, x []float32, l int) {
	w.attention = func(_ []int, q, k, v []float32) []float32 {
		return kvAttn(w.architecture, p.K[l], p.V[l], q, k, v)
	}
	w.block(l, x, []int{0, len(x) / w.D})
}
func kvLogits(w *weights, x []float32) []float32 {
	return w.linear(head, w.norm("model.norm", x), w.D, w.V)
}

// End-to-end teacher forcing. The next token is never in its own history.
func kvScore(w *weights, x []float32, targets []int) []kvPoint {
	require(len(x) == w.D*len(targets), "logits shape")
	results := make([]kvPoint, len(targets))
	for start := 0; start < len(targets); start += 128 {
		end := min(len(targets), start+128)
		y := kvLogits(w, x[start*w.D:end*w.D])
		for j, truth := range targets[start:end] {
			row := y[j*w.V : (j+1)*w.V]
			best, z := normalize(row)
			nll := z - float64(row[truth])
			require(nll >= 0 && nll < 1e6, "bad next-token likelihood")
			results[start+j] = kvPoint{truth, best, nll}
		}
	}
	return results
}
func kvHidden(w *weights, p kvPlan, ids []int) []float32 {
	x := w.embeddings(ids)
	for l := range w.Layers {
		kvBlock(w, p, x, l)
	}
	return x
}
func kvPredict(w *weights, p kvPlan, ids []int) []kvPoint {
	return kvScore(w, kvHidden(w, p, ids[:len(ids)-1]), ids[1:])
}
func kvWeights() *weights {
	zeroHash(zeroModel, zeroSHA)
	checkZeroInputs()
	debug.SetMemoryLimit(6300 << 20)
	debug.SetGCPercent(36)
	disk := loadArchive(zeroModel, root, 0)
	defer disk.close()
	w, _ := resident(disk.w)
	return w
}
func kvMeanNLL(z []kvPoint) float64 {
	s := 0.
	for _, p := range z {
		s += p.NLL
	}
	return s / float64(len(z))
}

func kvCalibrate(_ []string) {
	started := time.Now()
	w := kvWeights()
	cal := kvData()[:kvCal]
	const n = 512
	var delta [kvLayers]float64
	var lines strings.Builder
	fmt.Fprintln(&lines, "work,layer,points,nll,delta_vs_k8v8")
	for i, d := range cal {
		all := kvFixed("k8v8", 8, 8)
		x := w.embeddings(d.Tokens[:n])
		// Only this unchanged prefix is shared. Rerun the intervened layer
		// and every subsequent projection with the altered attention values.
		prefix := make([][]float32, kvLayers)
		for l := range kvLayers {
			prefix[l] = slices.Clone(x)
			kvBlock(w, all, x, l)
		}
		base := kvMeanNLL(kvScore(w, x, d.Tokens[1:n+1]))
		fmt.Fprintf(&lines, "%s,-1,%d,%.12f,0\n", d.Book.ID, n, base)
		fmt.Printf("cal %d %s k8v8 %.7f t=%.1fs\n", i, d.Book.ID, base, time.Since(started).Seconds())
		for l := range kvLayers {
			p := kvFixed("ablate", 8, 8, l)
			x = prefix[l]
			for r := l; r < kvLayers; r++ {
				kvBlock(w, p, x, r)
			}
			nll := kvMeanNLL(kvScore(w, x, d.Tokens[1:n+1]))
			delta[l] += (nll - base) / kvCal
			fmt.Fprintf(&lines, "%s,%d,%d,%.12f,%.12f\n", d.Book.ID, l, n, nll, nll-base)
			fmt.Printf("cal %d layer %2d delta %+.7f t=%.1fs\n", i, l, nll-base, time.Since(started).Seconds())
		}
		kvSave(kvRoot+"/calibration.csv", []byte(lines.String()))
	}
	rank := make([]int, kvLayers)
	for i := range rank {
		rank[i] = i
	}
	slices.SortStableFunc(rank, func(i, j int) int {
		if delta[i] < delta[j] {
			return -1
		}
		if delta[i] > delta[j] {
			return 1
		}
		return 0
	})
	kvJSON("rank.json", rank)
	fmt.Printf("frozen rank %v\n", rank)
}

func kvMacOne(args []string) {
	require(len(args) == 0, "kv-cal-check")
	w := kvWeights()
	ids := kvData()[0].Tokens[:17]
	for _, p := range kvPlans(nil) {
		points := kvPredict(w, p, ids)
		kvJSON("check/"+p.Name+".json", points)
		fmt.Printf("%s 16 positions, last %+v\n", p.Name, points[15])
	}
}
func kvEvaluate(args []string) {
	start := time.Now()
	rank := kvRank()
	plans := kvPlans(rank)
	data := kvData()[kvCal:]
	w := kvWeights()
	from, to := 0, len(data)
	if len(args) == 2 {
		from, to = iOf(args[0]), iOf(args[1])
	}
	require((len(args) == 0 || len(args) == 2) && from >= 0 && to <= len(data) && from < to, "kv-eval [from to]")
	for i := from; i < to; i++ {
		d := data[i]
		for _, p := range append(plans, kvFixed("reset1024", 16, 16)) {
			ids := d.Tokens
			if p.Name == "reset1024" {
				ids = ids[1024:]
			}
			points := kvPredict(w, p, ids)
			kvJSON("mac/"+d.Book.ID+"-"+p.Name+".json", points)
			fmt.Printf("mac %2d %s %-10s tail=%.7f t=%.1fs\n", i, d.Book.ID, p.Name, kvMeanNLL(points[len(points)-1024:]), time.Since(start).Seconds())
		}
	}
}
func init() {
	actions["kv-cal-check"] = kvMacOne
	actions["kv-calibrate"] = kvCalibrate
	actions["kv-eval"] = kvEvaluate
}
