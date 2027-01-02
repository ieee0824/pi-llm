package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

// This benchmark only sends the public agent schema and fixed, synthetic
// questions. It has no tool executor. Neither bodies nor keys are logged.
var evenQuestions = [2]string{
	"Without tools, write a Go function countPositiveEven(values []int) int that counts positive even integers. Use a loop. Only plain code. No package, tests, markdown or explanation.",
	"Now include zero as well. Keep the name and signature. Only plain Go code, no package, tools, markdown, tests or explanation.",
}

type liveTrial struct {
	Task    string     `json:"task"`
	Round   int        `json:"round"`
	Mode    string     `json:"mode"`
	Started time.Time  `json:"started"`
	Turns   []liveTurn `json:"turns"`
	Steps   []stepLog  `json:"steps,omitempty"`
	Stopped bool       `json:"interrupted"`
	Active  float64    `json:"prep_s"`
}
type liveTurn struct {
	controlTurn
	HTTP    int         `json:"http"`
	End     bool        `json:"eog"`
	Receipt *q4.Receipt `json:"receipt"`
	Draft   []int       `json:"draft"`
	First   float64     `json:"first_prediction_s"`
	Body    float64     `json:"first_content_s"`
	Code    float64     `json:"def_s,omitempty"`
	Total   float64     `json:"total_s"`
	Rate    float64     `json:"tps"`
	Warning bool        `json:"warning"`
}
type stepLog struct {
	Skip      int     `json:"skip"`
	Point     int     `json:"point"`
	Seconds   float64 `json:"seconds"`
	Cancelled bool    `json:"interrupted"`
	Remaining float64 `json:"overlap_s,omitempty"`
}
type probeBoard struct {
	*fixtures
	b      *q4.Board
	d      *drafts
	suffix []int
}

func openProbe(t *testing.T) *probeBoard {
	t.Helper()
	if os.Getenv("NUC_BENCH_BOARD") != "direct" {
		t.Skip("requires explicit access to an idle, dedicated NUC")
	}
	f := benchFixtures(t)
	d, e := draftConfig(f.root, f.vocab.Pieces, "utility", true)
	if e != nil || d.available() != "" {
		t.Fatal("draft unavailable", e)
	}
	suffix, e := f.vocab.Suffix()
	if e != nil {
		t.Fatal(e)
	}
	b := &q4.Board{Persistent: true, Timeout: 15 * time.Second}
	t.Cleanup(func() {
		if e := b.Close(); e != nil {
			t.Error(e)
		}
	})
	if e = b.With(context.Background(), func(q *q4.Channel, h q4.Hello) error {
		if e := benchReady(q, h); e != nil {
			return e
		}
		return d.probe(q)
	}); e != nil || !d.enabled {
		t.Fatal("not ready", e)
	}
	return &probeBoard{f, b, d, suffix}
}

func wireTools(s schema) []json.RawMessage {
	var list []json.RawMessage
	for _, x := range s.tools {
		var props []string
		for _, k := range x.props.keys {
			props = append(props, fmt.Sprintf(`%q:{"type":%q}`, k, x.props.obj(k).str("type")))
		}
		req, _ := json.Marshal(append([]string{}, x.required...))
		desc, _ := json.Marshal(x.desc)
		list = append(list, json.RawMessage(fmt.Sprintf(`{"type":"function","function":{"name":%q,"description":%s,"parameters":{"type":"object","properties":{%s},"required":%s}}}`, x.name, desc, strings.Join(props, ","), req)))
	}
	return list
}

const pads = 3730

func bodyFor(s schema, task, answer string) []byte {
	qs := questions[task]
	if task == "even" {
		qs = evenQuestions
	}
	msgs := []data{{"role": "user", "content": qs[0]}}
	if task == "history" {
		qs = [2]string{
			"Ignore the old text. Without tools, write a Go function sumNegative(values []int) int returning the sum of all negative elements. Use a loop. Only plain Go code. No package, tests, markdown or explanation.",
			"Now add a second return value for the number of negative elements. Only the Go function. No tools, package, markdown or explanation.",
		}
		msgs = []data{
			{"role": "user", "content": "Read archive.txt."},
			{"role": "assistant", "tool_calls": []data{{"type": "function", "id": "example", "function": data{"name": "read", "arguments": `{"path":"archive.txt"}`}}}},
			{"role": "tool", "tool_call_id": "example", "content": "Synthetic archive.\n" + strings.Repeat("pad ", pads) + "\nEnd."},
			{"role": "user", "content": qs[0]},
		}
	}
	if answer != "" {
		msgs = append(msgs, data{"role": "assistant", "content": answer}, data{"role": "user", "content": qs[1]})
	}
	body, e := json.Marshal(data{"model": Model, "stream": true, "messages": msgs, "tools": wireTools(s)})
	if e != nil {
		panic(e)
	}
	return body
}
func TestIdleFixture(t *testing.T) {
	f := benchFixtures(t)
	for _, name := range []string{"rises", "sign", "even", "history"} {
		body := bodyFor(f.tools, name, "")
		x, e := parseObject(body)
		if e != nil {
			t.Fatal(e)
		}
		c, e := prepare(x, q4.CurrentLimits, true, true)
		if e != nil || c.guide != f.tools.prompt(true, true) {
			t.Fatal("formatter", e)
		}
		if e = c.encode(q4.CurrentLimits, f.vocab.Encode); e != nil {
			t.Fatal(e)
		}
		if ref, ok := f.prev[name]; ok && hashIDs(c.ids) != ref[0].InputSHA {
			t.Fatal("input mismatch")
		}
		if name == "history" {
			if len(c.ids) != 4096 || c.input == "" || len(c.results) != 1 {
				t.Fatal("unexpected history fixture", len(c.ids))
			}
			t.Logf("history fixture %d inputs", len(c.ids))
		}
		if !q4.PublicGuide(c.ids, len(c.ids)-8) {
			t.Fatal("missing public guide")
		}
	}
}

type observed struct {
	controlTurn
	r *q4.Result
}
type trialHost struct {
	*probeBoard
	h       *handler
	srv     *httptest.Server
	key     string
	session string
	calls   chan observed
	drained chan struct{}
	step    chan time.Time
	steps   []stepLog
	stepEnd time.Time
}

func (p *probeBoard) host(t *testing.T, mode string) *trialHost {
	t.Helper()
	t.Setenv("NUC_IDLE_PREFILL", "1")
	a := &trialHost{probeBoard: p, key: randomID(32), session: "ses_" + randomID(12), calls: make(chan observed, 2), drained: make(chan struct{}, 2), step: make(chan time.Time, 1)}
	h := newHandler(a.key, q4.CurrentLimits, p.vocab.Encode, func(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
		if req.Drafter == nil || req.Limit != 1024 || req.Session == nil || !req.Session.Guide {
			return nil, errors.New("unexpected client request")
		}
		var buf strings.Builder
		send := emit
		if mode == "hold" {
			send = func(text string) { buf.WriteString(text) }
		}
		r, e := p.b.Generate(ctx, p.vocab, req, q4.Options{}, send)
		if e != nil {
			return nil, e
		}
		if mode == "hold" {
			emit(buf.String())
		}
		a.calls <- observed{controlTurn{len(req.IDs), len(r.Tokens), hashIDs(req.IDs), hashTop(r.Tokens)}, r}
		return r, nil
	})
	h.dedicated, h.fast, h.draft = true, true, p.d.request
	h.track = &tracker{slots: 2, guide: true, suffix: p.suffix, clear: func() error { return p.b.Clear(context.Background(), true) }}
	if mode != "off" && mode != "hold" && mode != "stream" {
		var e error
		h.idle, e = newIdlePrep(true, h.track, p.vocab, p.b)
		if e != nil || h.idle == nil {
			t.Fatal("idle disabled", e)
		}
		advance := h.idle.advance
		h.idle.advance = func(ctx context.Context, ids, prev []int, req q4.Reservation, old *q4.Receipt) (*q4.Receipt, error) {
			begin := time.Now()
			if len(a.steps) == 0 {
				a.step <- begin
			}
			out, e := advance(ctx, ids, prev, req, old)
			now := time.Now()
			if e == nil {
				a.steps = append(a.steps, stepLog{Skip: out.Skipped, Point: out.Points[0], Seconds: now.Sub(begin).Seconds(), Cancelled: ctx.Err() != nil})
				a.stepEnd = now
			}
			return out, e
		}
	}
	a.h = h
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if r.Method == "POST" {
			a.drained <- struct{}{}
		}
	}))
	if !a.srv.Listener.Addr().(*net.TCPAddr).IP.IsLoopback() {
		t.Fatal("not loopback")
	}
	return a
}

func (a *trialHost) close(t *testing.T) {
	a.srv.Close()
	a.h.idle.shutdown()
	if e := a.h.track.reset(); e != nil {
		t.Error("session clear", e)
		return
	}
	if e := a.b.With(context.Background(), benchReady); e != nil {
		t.Error("state after trial", e)
	}
}

func (a *trialHost) post(t *testing.T, task, answer string) (liveTurn, string, time.Time) {
	t.Helper()
	raw := bodyFor(a.tools, task, answer)
	ctx, cancel := context.WithTimeout(context.Background(), 420*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", a.srv.URL+"/v1/chat/completions", bytes.NewReader(raw))
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Authorization", "Bearer "+a.key)
	req.Header.Set("X-Opencode-Session-Id", a.session)
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	res, e := a.srv.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	x := liveTurn{HTTP: res.StatusCode}
	if x.HTTP != 200 {
		t.Fatal("HTTP", x.HTTP)
	}
	var got strings.Builder
	var stopped, done bool
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		line, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		if line == "[DONE]" {
			done = true
			break
		}
		var chunk struct {
			Error   json.RawMessage
			Choices []struct {
				Delta struct {
					Content string
					Calls   json.RawMessage `json:"tool_calls"`
				}
				Finish string `json:"finish_reason"`
			}
		}
		if json.Unmarshal([]byte(line), &chunk) != nil || chunk.Error != nil {
			t.Fatal("bad SSE or guest error")
		}
		for _, c := range chunk.Choices {
			if c.Delta.Calls != nil || c.Finish == "tool_calls" {
				t.Fatal("unexpected proposal, never executed")
			}
			if c.Finish == "stop" {
				stopped = true
			}
			if c.Delta.Content == "" {
				continue
			}
			got.WriteString(c.Delta.Content)
			elapsed := time.Since(start).Seconds()
			if x.Body == 0 {
				x.Body = elapsed
			}
			if x.Code == 0 && strings.Contains(got.String(), "def ") {
				x.Code = elapsed
			}
		}
	}
	x.Total = time.Since(start).Seconds()
	if e = sc.Err(); e != nil || !done || !stopped || x.Body == 0 {
		t.Fatal("incomplete stream", e)
	}
	select {
	case <-a.drained:
	case <-ctx.Done():
		t.Fatal("handler did not finish")
	}
	o := <-a.calls
	r := o.r
	x.controlTurn = o.controlTurn
	x.First = r.Started.Sub(start).Seconds() + r.Times[0]
	x.End, x.Draft, x.Rate, x.Receipt = r.EOG, r.Draft, r.Speed(), r.Receipt
	x.Warning = strings.HasPrefix(got.String(), unhandled)
	if x.Receipt == nil || len(x.Draft) != 4 || !x.End || !a.d.enabled {
		t.Fatal("unconfirmed completion")
	}
	if ref, ok := a.prev[task]; ok {
		i := 0
		if answer != "" {
			i++
		}
		if ref[i] != x.controlTurn {
			t.Fatal("mismatch with original Go/agent", task, i, x.controlTurn)
		}
	}
	return x, got.String(), start
}
func (p *probeBoard) runTrial(t *testing.T, task string, round int, mode string) liveTrial {
	t.Helper()
	a := p.host(t, mode)
	defer a.close(t)
	x := liveTrial{Task: task, Round: round, Mode: mode, Started: time.Now()}
	first, text, _ := a.post(t, task, "")
	x.Turns = append(x.Turns, first)
	if first.Receipt.Reason != "guide" || first.Receipt.Skipped != q4.GuidePos {
		t.Fatal("guide restore")
	}
	if task == "sign" {
		if !first.Warning || first.Code <= 0 || mode == "stream" && first.Code >= first.Total-1 {
			t.Fatal("display timing or missing warning", first)
		}
		return x
	}
	switch mode {
	case "ready":
		if a.h.idle.done == nil {
			t.Fatal("no idle job")
		}
		select {
		case <-a.h.idle.done:
		case <-time.After(100 * time.Second):
			t.Fatal("preparation timeout")
		}
	case "during":
		select {
		case at := <-a.step:
			time.Sleep(max(0, 150*time.Millisecond-time.Since(at)))
		case <-time.After(10 * time.Second):
			t.Fatal("no step")
		}
	}
	second, _, at := a.post(t, task, text)
	x.Turns = append(x.Turns, second)
	a.h.idle.shutdown()
	x.Steps = a.steps
	if len(x.Steps) > 0 && a.stepEnd.After(at) {
		x.Steps[len(x.Steps)-1].Remaining = a.stepEnd.Sub(at).Seconds()
	}
	stats := a.h.track.stats
	x.Stopped, _ = stats["idle_interrupted"].(bool)
	x.Active, _ = stats["idle_s"].(float64)
	if stats["idle_failed"] == true || mode != "off" && stats["idle_steps"] != len(x.Steps) {
		t.Fatal("idle preparation failed", x.Steps)
	}
	base := first.Receipt.Points[0]
	if second.Receipt.Reason != "hit" || second.Receipt.Skipped != base+16*len(x.Steps) {
		t.Fatal("unexpected restore", second.Receipt, x.Steps)
	}
	if mode == "ready" && (x.Stopped || len(x.Steps) == 0) || mode == "immediate" && (!x.Stopped || len(x.Steps) != 0) ||
		mode == "during" && (!x.Stopped || len(x.Steps) != 1 || !x.Steps[0].Cancelled || x.Steps[0].Remaining <= 0) {
		t.Fatal("interruption mismatch", mode, x.Stopped, x.Steps)
	}
	return x
}

func TestIdleBoard(t *testing.T) {
	p := openProbe(t)
	out := benchOutput(t)
	refs := map[string][]liveTurn{}
	run := func(task string, round int, mode string) {
		t.Helper()
		t.Log(time.Now().Format(time.RFC3339), task, round, mode)
		x := p.runTrial(t, task, round, mode)
		if t.Failed() {
			t.FailNow()
		}
		if prev, ok := refs[task]; ok {
			for i, y := range x.Turns {
				if prev[i].controlTurn != y.controlTurn || prev[i].End != y.End {
					t.Fatal("changed prediction or input", task, i)
				}
			}
		} else {
			refs[task] = x.Turns
		}
		if err := json.NewEncoder(out).Encode(x); err != nil {
			t.Fatal(err)
		}
		y := x.Turns[len(x.Turns)-1]
		t.Logf("%s %s first content %.3fs def %.3fs skip %d prep %.3fs n=%d interrupted=%v", task, mode, y.Body, y.Code, y.Receipt.Skipped, x.Active, len(x.Steps), x.Stopped)
	}
	run("sign", 1, "hold")
	run("sign", 1, "stream")
	for i, order := range [][2]string{{"off", "ready"}, {"ready", "off"}, {"off", "ready"}} {
		for _, task := range []string{"rises", "even"} {
			for _, mode := range order {
				run(task, i+1, mode)
			}
		}
	}
	run("rises", 4, "immediate")
	run("rises", 4, "during")
}
func TestIdleLong(t *testing.T) {
	p := openProbe(t)
	out := benchOutput(t)
	var control []liveTurn
	for _, mode := range []string{"off", "ready", "during"} {
		t.Log(time.Now().Format(time.RFC3339), "history", mode)
		x := p.runTrial(t, "history", 1, mode)
		if t.Failed() {
			t.FailNow()
		}
		if x.Turns[0].Inputs != 4096 {
			t.Fatal("expected 4096 inputs", x.Turns[0].Inputs)
		}
		if control != nil {
			for i, v := range x.Turns {
				if v.controlTurn != control[i].controlTurn || !v.End {
					t.Fatal("4K prediction mismatch", mode, i)
				}
			}
		} else {
			control = x.Turns
		}
		if e := json.NewEncoder(out).Encode(x); e != nil {
			t.Fatal(e)
		}
		v := x.Turns[1]
		t.Logf("first %.3f next %.3f skipped %d prep %.3f steps %d", x.Turns[0].Body, v.Body, v.Receipt.Skipped, x.Active, len(x.Steps))
	}
}
