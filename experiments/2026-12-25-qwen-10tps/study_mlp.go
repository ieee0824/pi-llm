//go:build qwenstudy

package main

import (
	"cmp"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"hash/crc32"
	"math"
	"math/rand/v2"
	"os"
	"slices"
)

const (
	inD  = 2 * d
	outD = 1024
	mb   = 512
)

var hidD = 128

type draftModel struct {
	Out  []int
	W, H []float32
}
type draftData struct {
	x     []float32
	y     []int
	spans []int
}

var embLayout = q.Layout()[0]

func embWord(blob []byte, id int, dst []float32) {
	t := embLayout
	for j := range d {
		p := t.Off + id/16*d*8 + j/8*64 + id%16*4 + j%4
		sc := math.Float32frombits(q.LE.Uint32(blob[t.Scales+(id*(d/32)+j/32)*4:]))
		dst[j] = float32(int(blob[p]>>(j/4%2*4)&15)-8) * sc
	}
}
func unit(a []float32) {
	var ss float64
	for _, v := range a {
		ss += float64(v) * float64(v)
	}
	inv := float32(1 / math.Sqrt(ss/float64(len(a))+1e-12))
	for i := range a {
		a[i] *= inv
	}
}
func (data *draftData) add(blob []byte, set []sample) {
	em := map[int][]float32{}
	for _, s := range set {
		for j := 0; j+1 < s.Tail; j++ {
			id := s.Top[j]
			if em[id] == nil {
				v := make([]float32, d)
				embWord(blob, id, v)
				unit(v)
				em[id] = v
			}
			off := len(data.x)
			data.x = append(data.x, s.Hidden[j*d:][:d]...)
			unit(data.x[off:])
			data.x = append(data.x, em[id]...)
			data.y = append(data.y, s.Top[j+1])
		}
		data.spans = append(data.spans, len(data.y))
	}
}
func initMat(gen *rand.Rand, k, n int) []float32 {
	a := make([]float32, k*n)
	scale := float32(math.Sqrt(6 / float64(k+n)))
	for j := range a {
		a[j] = (gen.Float32()*2 - 1) * scale
	}
	return a
}

type adamState struct {
	M, V []float32
	T    int
}

func (a *adamState) step(w, g []float32, lr float32) {
	a.T++
	if a.M == nil {
		a.M = make([]float32, len(w))
		a.V = make([]float32, len(w))
	}
	gain := lr * float32(math.Sqrt(1-math.Pow(.999, float64(a.T)))/(1-math.Pow(.9, float64(a.T))))
	for j, v := range g {
		u := a.M[j]*.9 + .1*v
		z := a.V[j]*.999 + .001*v*v
		a.M[j], a.V[j] = u, z
		w[j] -= gain * u / (float32(math.Sqrt(float64(z))) + 1e-8)
	}
}
func transData(a, out []float32, m, k int) {
	for i := range m {
		for j, v := range a[i*k:][:k] {
			out[j*m+i] = v
		}
	}
}
func reluNet(net *draftModel, x, h, y []float32, n int) {
	hidD := len(net.W) / inD
	product(x, net.W, h, n, hidD, inD)
	for i, v := range h[:n*hidD] {
		h[i] = max(v, 0)
	}
	product(h, net.H, y, n, outD, hidD)
}
func soft(p []float32) int {
	a := 0
	for j, x := range p {
		if x > p[a] {
			a = j
		}
	}
	peak := p[a]
	var sum float32
	for j, x := range p {
		w := float32(math.Exp(float64(x - peak)))
		p[j] = w
		sum += w
	}
	if !(sum > 0) {
		panic("bad probability")
	}
	inv := 1 / sum
	for j := range p {
		p[j] *= inv
	}
	return a
}
func (net *draftModel) test(tag string, set *draftData, details bool) {
	h := make([]float32, mb*hidD)
	y := make([]float32, mb*outD)
	guess := make([]int, len(set.y))
	prob := make([]float32, len(set.y))
	count := 0
	for i := 0; i < len(set.y); i += mb {
		n := min(mb, len(set.y)-i)
		reluNet(net, set.x[i*inD:], h, y, n)
		for j := range n {
			scores := y[j*outD:][:outD]
			idx := soft(scores)
			guess[i+j] = net.Out[idx]
			prob[i+j] = scores[idx]
			if guess[i+j] == set.y[i+j] {
				count++
			}
		}
	}
	fmt.Printf(" %s=%d/%d(%.2f%%)", tag, count, len(set.y), 100*float64(count)/float64(len(set.y)))
	if !details {
		return
	}
	fmt.Println()
	for _, cut := range []float32{0, .5, .75, .9, .98} {
		first, hit, tried := 0, 0, 0
		for _, last := range set.spans {
			for i := first; i+1 < last; i++ {
				if guess[i] < 0 || prob[i] < cut {
					continue
				}
				tried++
				if guess[i] == set.y[i] {
					hit++
					i++
				}
			}
			first = last
		}
		// No teacher answers on device. Replace only the body cost, retain
		// the exact same per-token head cost. This excludes draft overhead.
		n := len(set.y)
		ms := (float64(n-tried-hit)*115 + float64(tried)*188 + float64(n)*36) / float64(n)
		fmt.Printf("  %s p>=%.2f tries=%d/%d hit=%d rate=%.2f%% projection_ms=%.3f\n", tag, cut, tried, n, hit, 100*float64(hit)/float64(max(1, tried)), ms)
	}
}
func draftStudy() {
	extended := readInt(3, 0)
	broad := readInt(6, 0)
	hidD = readInt(4, 128)
	if broad < 0 || broad > 6 || extended < 0 || extended > 8 || (hidD != 128 && hidD != 256 && hidD != 512 && hidD != 1024) {
		panic("draft config")
	}
	dst := "draft"
	if extended != 0 || hidD != 128 {
		dst = fmt.Sprintf("more-%d-%d", extended, hidD)
	}
	method := ""
	if len(os.Args) > 5 {
		method = os.Args[5]
		if method != "hard" && method != "mix" && method != "mid" && method != "soft" && method != "top2" {
			panic("unknown draft tap")
		}
		if method != "hard" {
			dst = os.Args[5] + "-" + dst
		}
	}
	if broad > 0 {
		if method == "mix" || method == "mid" {
			panic("broad taps not captured")
		}
		dst = fmt.Sprintf("broad%d-%s", broad, dst)
	}
	blob := read("build/qwen/boot/model.sfm")
	if crc32.ChecksumIEEE(blob) != 0xbe34a60c {
		panic("model")
	}
	train := draftData{x: make([]float32, 0, (80000+extended*64*192+broad*64*128)*inD)}
	var dev, extra draftData
	for i := range 13 {
		var set []sample
		loadDraftData(dst, shard(i), &set)
		if i < 12 {
			train.add(blob, set)
		} else {
			extra.add(blob, set)
		}
	}
	for i := range extended {
		var set []sample
		loadDraftData(dst, extendedShard(i), &set)
		train.add(blob, set)
	}
	for i := range broad {
		var set []sample
		load(broadShard(i), &set)
		train.add(blob, set)
	}
	var data []sample
	loadDraftData(dst, "dev", &data)
	dev.add(blob, data[:6])
	counts := make([]int, pieces)
	ids := make([]int, pieces)
	for _, id := range train.y {
		counts[id]++
	}
	for j := range ids {
		ids[j] = j
	}
	slices.SortFunc(ids, func(a, b int) int {
		if v := cmp.Compare(counts[b], counts[a]); v != 0 {
			return v
		}
		return cmp.Compare(a, b)
	})
	table := make([]int, pieces)
	for i := range table {
		table[i] = outD - 1
	}
	labels := slices.Clone(ids[:outD])
	labels[outD-1] = -1
	for j, id := range labels[:outD-1] {
		table[id] = j
	}
	gen := rand.New(rand.NewPCG(42, 10))
	net := draftModel{labels, initMat(gen, inD, hidD), initMat(gen, hidD, outD)}
	fmt.Printf("train=%d held=%d dev=%d dims=%d,%d,%d weights=%d batch=%d\n", len(train.y), len(extra.y), len(dev.y), inD, hidD, outD, len(net.W)+len(net.H), mb)
	n := len(train.y)
	teacher := makeSoft(method, blob, labels, table, extended, broad, n)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	var aw, ah adamState
	x := make([]float32, mb*inD)
	h := make([]float32, mb*hidD)
	y := make([]float32, mb*outD)
	xt := make([]float32, len(x))
	ht := make([]float32, len(h))
	yt := make([]float32, len(y))
	bT := make([]float32, len(net.H))
	dx := make([]float32, len(h))
	gH := make([]float32, len(net.H))
	gW := make([]float32, len(net.W))
	epochs := readInt(2, 12)
	for epoch := range epochs {
		gen.Shuffle(n, func(i, j int) { order[i], order[j] = order[j], order[i] })
		trainCorrect := 0
		loss := 0.
		lr := float32(.0015 * (.6 + .4*math.Cos(float64(epoch)*math.Pi/float64(epochs))))
		for batch := range slices.Chunk(order, mb) {
			rows := len(batch)
			for j, i := range batch {
				copy(x[j*inD:], train.x[i*inD:][:inD])
			}
			reluNet(&net, x, h, y, rows)
			for j, i := range batch {
				v := y[j*outD:][:outD]
				best := soft(v)
				label := table[train.y[i]]
				if labels[best] == train.y[i] {
					trainCorrect++
				}
				loss -= math.Log(float64(max(1e-30, v[label])))
				teacher.subtract(v, i, label)
				for k := range v {
					v[k] /= float32(rows)
				}
			}
			transData(net.H, bT, outD, hidD)
			product(y, bT, dx, rows, hidD, outD)
			for j, v := range h[:rows*hidD] {
				if v <= 0 {
					dx[j] = 0
				}
			}
			transData(y, yt, rows, outD)
			transData(h, ht, rows, hidD)
			product(yt, ht, gH, outD, hidD, rows)
			transData(dx, ht, rows, hidD)
			transData(x, xt, rows, inD)
			product(ht, xt, gW, hidD, inD, rows)
			aw.step(net.W, gW, lr)
			ah.step(net.H, gH, lr)
		}
		fmt.Printf("epoch=%d loss=%.5f train=%.2f%%", epoch+1, loss/float64(n), 100*float64(trainCorrect)/float64(n))
		net.test("teacher-validation", &extra, false)
		net.test("dev", &dev, false)
		fmt.Println()
	}
	net.test("teacher-validation", &extra, true)
	net.test("dev", &dev, true)
	save(dst, net)
}
