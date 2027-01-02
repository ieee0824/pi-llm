package chat

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const (
	smallModel    = "/Volumes/Cache/AI-Models/Qwen2.5-Coder-0.5B-Instruct/small-draft1/coder-q4_0.gguf"
	coderControl  = 151643
	targetControl = 248044
	coderSize     = 151936
	draftContext  = 8192
)

type bridge struct {
	target   []string
	encode   map[string]int
	toTarget map[int]int
	single   [256]int
}

func bridgeFor(target, coder []string) (*bridge, error) {
	if len(target) != q4.VocabSize || len(coder) != coderSize ||
		!slices.Equal(coder[coderControl:coderControl+3], []string{"<|endoftext|>", "<|im_start|>", "<|im_end|>"}) {
		return nil, errors.New("unexpected draft vocabulary")
	}
	b := &bridge{target: target, encode: make(map[string]int, coderControl), toTarget: make(map[int]int, coderControl)}
	for id, piece := range coder[:coderControl] {
		if piece != "" {
			b.encode[piece] = id
		}
	}
	for id, piece := range target[:targetControl] {
		if code, ok := b.encode[piece]; ok {
			b.toTarget[code] = id
		}
	}
	for i := range b.single {
		id, ok := b.encode[string([]byte{byte(i)})]
		if !ok {
			return nil, errors.New("draft byte missing")
		}
		b.single[i] = id
	}
	for _, piece := range []string{"user", "\n", "assistant"} {
		if _, ok := b.encode[piece]; !ok {
			return nil, errors.New("draft template token missing")
		}
	}
	return b, nil
}

// Literal bytes from user input must never be converted to control IDs.
func (b *bridge) forward(dst, ids []int) []int {
	for _, id := range ids {
		p := b.target[id]
		if code, ok := b.encode[p]; ok {
			dst = append(dst, code)
		} else {
			for j := range len(p) {
				dst = append(dst, b.single[p[j]])
			}
		}
	}
	return dst
}
func (b *bridge) prompt(ids []int) []int {
	suffix := []int{248046, 198, 248045, 74455, 198, 248068, 248069}
	if n := bodyEnd(ids, suffix); n > 0 {
		ids = ids[:n]
	}
	if len(ids) >= 16 && slices.Equal(ids[13:16], []int{248045, 846, 198}) {
		ids = ids[16:]
	}
	body := b.forward(nil, ids[max(0, len(ids)-512):])
	nl := b.encode["\n"]
	prefix := []int{coderControl + 1, b.encode["user"], nl}
	prefix = append(prefix, body[max(0, len(body)-2048):]...)
	return append(prefix, coderControl+2, nl, coderControl+1, b.encode["assistant"], nl)
}

type guess struct {
	id   int
	prob float64
}

func parseGuesses(line string, width int) ([]guess, error) {
	fields := strings.Fields(line)
	bad := errors.New("invalid draft prediction")
	if len(fields)%2 != 0 || len(fields) > 2*width {
		return nil, bad
	}
	out := make([]guess, len(fields)/2)
	for i := range out {
		id, e := strconv.Atoi(fields[2*i])
		p, f := strconv.ParseFloat(fields[2*i+1], 64)
		if e != nil || f != nil || id < 0 || id >= coderSize || math.IsNaN(p) || p < 0 || p > 1 {
			return nil, bad
		}
		out[i] = guess{id, p}
	}
	return out, nil
}
func (b *bridge) choose(rows []guess, remaining int, policy string) []int {
	var ids []int
	for i := 0; i < min(len(rows), 3, remaining-1); i++ {
		u := rows[i]
		id, ok := b.toTarget[u.id]
		if !ok || policy == "pipeline" && u.prob < .80 {
			break
		}
		ids = append(ids, id)
	}
	if policy == "utility" && len(ids) > 0 {
		// Cost ratios measured on the NUC. Account for the target's bonus
		// or correction token, even when the first offer is rejected.
		p := rows[0].prob
		pair := (1 + p) / 1.620
		if len(ids) == 3 {
			q, r := rows[1].prob, rows[2].prob
			if (1+p+p*q+p*q*r)/2.763 > max(1, pair) {
				return ids
			}
		}
		if pair <= 1 {
			return nil
		}
		return ids[:1]
	}
	if len(ids) == 3 {
		return ids
	}
	return ids[:min(1, len(ids))]
}

type drafts struct {
	policy, helper, model string
	target                []string
	mapping               *bridge
	loaded                <-chan struct{}
	loadErr               error
	enabled               bool
	overlap               bool
}

func newDrafts(root string, target []string, fast bool) (*drafts, error) {
	policy, ok := os.LookupEnv("NUC_DRAFT")
	if !ok {
		policy = "utility"
	}
	return draftConfig(root, target, policy, fast)
}

func draftConfig(root string, target []string, policy string, fast bool) (*drafts, error) {
	switch policy {
	case "off":
		return nil, nil
	case "pipeline", "utility":
	default:
		return nil, errors.New("NUC_DRAFT: off, utility, pipeline")
	}
	return &drafts{policy: policy, helper: filepath.Join(root, q4.Build, "draft"), model: smallModel, target: target, overlap: fast}, nil
}
func (d *drafts) available() string {
	if info, e := os.Stat(d.helper); e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "Macのヘルパーがありません"
	}
	if info, e := os.Stat(d.model); e != nil || !info.Mode().IsRegular() {
		return "Cacheの小型モデルがありません"
	}
	return ""
}

// TerminalDraft is explicit and scoped to one question. Decode verifies
// Q4 DRAFT support before running the helper or submitting a prompt.
func TerminalDraft(root string, v *q4.Vocab, policy string) (q4.Drafter, func(), error) {
	d, err := draftConfig(root, v.Pieces, policy, true)
	if err != nil {
		return nil, nil, err
	}
	if d == nil {
		return nil, func() {}, nil
	}
	if reason := d.available(); reason != "" {
		return nil, nil, errors.New(reason)
	}
	d.enabled = true
	draft, finish := d.request()
	return draft, finish, nil
}

func (d *drafts) disable(reason string) {
	d.enabled = false
	fmt.Fprintf(os.Stderr, "NUC: 0.5B先読みを停止し、通常生成を使います（%s）。\n", reason)
}
func (d *drafts) probe(q *q4.Channel) error {
	reply, err := q.Ask("Q4 DRAFT")
	if err != nil {
		return err
	}
	if reply == q4.Missing {
		d.disable("未対応のEFI")
		return nil
	}
	if reply != "Q4 DRAFT 1 3" {
		return errors.New("先読み機能を確認できません")
	}
	if reason := d.available(); reason != "" {
		d.disable(reason)
		return nil
	}
	d.enabled = true
	fmt.Fprintf(os.Stderr, "NUC: Qwen2.5-Coder-0.5B 先読み有効 (%s)\n", d.policy)
	return nil
}

type job struct {
	ids   []int
	width int
}
type draftReply struct {
	rows    []guess
	mapping *bridge
	base    []int
}
type worker struct {
	owner   *drafts
	ctx     context.Context
	cancel  context.CancelFunc
	jobs    chan job
	replies chan draftReply
	done    chan error
	next    job
	active  []int
	ready   chan struct{}
	started bool
}

func (d *drafts) request() (q4.Drafter, func()) {
	if !d.enabled {
		return nil, func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &worker{owner: d, ctx: ctx, cancel: cancel, jobs: make(chan job, 1), replies: make(chan draftReply, 1), done: make(chan error, 1)}
	return w, w.close
}

// The worker owns the helper process and its pipes. Only the static token
// mapping survives a turn. Never give the worker access to the NUC socket.
func (w *worker) Prime(ids []int) {
	if w.started {
		return
	}
	w.started = true
	w.ready = make(chan struct{})
	go func() {
		err := w.run(ids)
		select {
		case <-w.ready:
		default:
			close(w.ready)
		}
		close(w.replies)
		w.done <- err
	}()
	if !w.owner.overlap {
		<-w.ready
	}
}
func (w *worker) close() {
	defer w.cancel()
	if !w.started {
		return
	}
	close(w.jobs)
	if w.owner.loaded != nil {
		select {
		case <-w.ready:
		default:
			// No usable worker by the end of this turn. Release only this
			// question; the launcher can finish loading the shared vocabulary.
			w.cancel()
			<-w.done
			return
		}
	}
	timer := time.AfterFunc(5*time.Second, w.cancel)
	defer timer.Stop()
	if err := <-w.done; err != nil {
		w.owner.disable("ヘルパーの応答を確認できません")
	}
}

// preload is owned by the interactive launcher. Only the public vocabulary
// mapping is shared. Closing loaded publishes both the mapping and its error.
func (d *drafts) preload(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	d.loaded = done
	go func() {
		defer close(done)
		d.loadErr = d.load(ctx)
	}()
	return func() { cancel(); <-done }
}

func (d *drafts) load(ctx context.Context) error {
	if d.mapping != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, d.helper, d.model, "pieces").Output()
	if err != nil {
		return err
	}
	pieces, err := q4.ReadPieces(raw, coderSize)
	if err != nil {
		return err
	}
	d.mapping, err = bridgeFor(d.target, pieces)
	return err
}
func (w *worker) run(ids []int) (err error) {
	d := w.owner
	if d.loaded != nil {
		select {
		case <-w.ctx.Done():
			return nil
		case <-d.loaded:
			if d.loadErr != nil {
				return d.loadErr
			}
		}
	} else if err = d.load(w.ctx); err != nil {
		return err
	}
	cmd := exec.CommandContext(w.ctx, d.helper, d.model, "metal", strconv.Itoa(draftContext))
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() {
		in.Close()
		if err != nil {
			w.cancel()
		}
		if e := cmd.Wait(); err == nil {
			err = e
		}
	}()
	reader := bufio.NewReaderSize(out, 1024)
	query := func(j job) ([]guess, error) {
		kill := time.AfterFunc(30*time.Second, w.cancel)
		defer kill.Stop()
		if _, err := io.WriteString(in, q4.AppendIDs(strconv.Itoa(j.width), j.ids)+"\n"); err != nil {
			return nil, err
		}
		line, err := reader.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		return parseGuesses(string(line), j.width)
	}
	if _, err = query(job{}); err != nil {
		return err
	}
	close(w.ready)
	base := d.mapping.prompt(ids)
	j := job{base, 4}
	for {
		rows, err := query(j)
		if err != nil {
			return err
		}
		select {
		case w.replies <- draftReply{rows, d.mapping, base}:
		case <-w.ctx.Done():
			return w.ctx.Err()
		}
		var ok bool
		select {
		case j, ok = <-w.jobs:
			if !ok {
				return nil
			}
		case <-w.ctx.Done():
			return w.ctx.Err()
		}
	}
}
func (w *worker) Propose(committed []int, remaining int) []int {
	w.next = job{}
	var r draftReply
	select {
	case got, ok := <-w.replies:
		if !ok {
			return nil
		}
		r = got
	default:
		return nil // Late. Leave the outstanding job intact.
	}
	if w.active == nil {
		w.active = r.base
	}
	prefix := r.mapping.forward(slices.Clone(r.base), committed)
	k := 1
	if remaining >= 4 {
		k = 3
	}
	if len(prefix)+k >= draftContext {
		return nil
	}
	var offer []int
	n := len(prefix) - len(w.active)
	if n >= 0 && n < len(r.rows) && slices.Equal(prefix[:len(w.active)], w.active) {
		match := true
		for i := 0; i < n; i++ {
			if r.rows[i].id != prefix[len(w.active)+i] {
				match = false
				break
			}
		}
		if match {
			offer = r.mapping.choose(r.rows[n:min(len(r.rows), n+k)], remaining, w.owner.policy)
		}
	}
	w.active = prefix
	w.next = job{prefix, min(len(offer)+4, remaining, draftContext-len(prefix))}
	return offer
}
func (w *worker) Ahead() {
	if w.next.width > 0 {
		select {
		case w.jobs <- w.next:
		case <-w.ctx.Done():
		}
		w.next = job{}
	}
}
