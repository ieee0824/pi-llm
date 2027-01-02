package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func fakeHandler(output string) *handler {
	h := newHandler("test", q4.CurrentLimits, func(string, int) ([]int, error) { return []int{1, 2, 3}, nil },
		func(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
			req.Progress()
			for _, r := range output {
				emit(string(r))
			}
			return &q4.Result{Tokens: make([]q4.Prediction, 2), EOG: true}, nil
		})
	h.dedicated, h.fast = true, true
	return h
}
func postReq(raw string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(raw))
	req.Header.Set("Authorization", "Bearer test")
	return req
}
func serve(h *handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
func post(h *handler, extra string) *httptest.ResponseRecorder {
	return serve(h, postReq("{"+userRequest+extra+"}"))
}
func TestAuthAndInvalidRequests(t *testing.T) {
	h := fakeHandler("ok")
	req := httptest.NewRequest("GET", "/v1/models?q=test", nil)
	if serve(h, req).Code != 401 {
		t.Fatal("unauthorized")
	}
	req.Header.Set("Authorization", "Bearer test")
	if w := serve(h, req); w.Code != 200 || !strings.Contains(w.Body.String(), Model) {
		t.Fatal(w)
	}
	req.Header.Add("Authorization", "Bearer test")
	if serve(h, req).Code != 401 {
		t.Fatal("duplicate auth")
	}
	req.URL.Path = "/v1/other"
	if serve(h, req).Code != 404 {
		t.Fatal("unknown path")
	}
	h.generate = func(context.Context, q4.Request, func(string)) (*q4.Result, error) {
		t.Fatal("unexpected generation")
		return nil, nil
	}
	for _, raw := range []string{"", "!", "{}", strings.Repeat("x", 1<<20+1)} {
		if serve(h, postReq(raw)).Code != 400 {
			t.Fatal("invalid body")
		}
	}
	h.encode = func(string, int) ([]int, error) { return nil, q4.ErrBounds }
	if w := post(h, ""); w.Code != 400 || !strings.Contains(w.Body.String(), "32,768") {
		t.Fatal(w)
	}
	h.encode = func(string, int) ([]int, error) { return nil, errors.New("private failure") }
	if w := post(h, ""); w.Code != 500 || strings.Contains(w.Body.String(), "private failure") {
		t.Fatal(w)
	}
}
func TestJSONAndStreaming(t *testing.T) {
	const msg = "おはよう"
	for _, dedicated := range []bool{true, false} {
		h := fakeHandler(msg)
		h.dedicated = dedicated
		w := post(h, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), msg) || !strings.Contains(w.Body.String(), `"total_tokens":5`) {
			t.Fatal(w)
		}
		w = post(h, `,"stream":true,`+readWrite)
		text, finish, calls := streamParts(t, w)
		if text != msg || finish != "stop" || len(calls) > 0 {
			t.Fatal(text, finish, calls)
		}
	}
}
func streamParts(t *testing.T, w *httptest.ResponseRecorder) (string, string, []function) {
	t.Helper()
	if w.Code != 200 || !w.Flushed || !strings.HasSuffix(w.Body.String(), "data: [DONE]\n\n") {
		t.Fatal(w)
	}
	var buf strings.Builder
	var finish string
	var calls []function
	var roles, usage int
	for _, line := range strings.Split(w.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		var e struct {
			Choices []struct {
				Delta struct {
					Role, Content string
					Calls         []struct{ Function function } `json:"tool_calls"`
				}
				Finish string `json:"finish_reason"`
			}
			Usage map[string]int
		}
		if err := json.Unmarshal([]byte(line[6:]), &e); err != nil {
			t.Fatal(err)
		}
		if e.Usage != nil {
			usage++
		}
		for _, p := range e.Choices {
			if p.Delta.Role == "assistant" {
				roles++
			}
			buf.WriteString(p.Delta.Content)
			for _, call := range p.Delta.Calls {
				calls = append(calls, call.Function)
			}
			if p.Finish != "" {
				finish = p.Finish
			}
		}
	}
	if roles != 1 || usage != 1 {
		t.Fatal("missing role or usage", w)
	}
	return buf.String(), finish, calls
}

func TestToolStreaming(t *testing.T) {
	const streamed = `,"stream":true,` + readWrite
	raw := "<write>\ndream.go\npackage main\n</write>"
	for _, v := range []string{raw, ` {"name":"write","arguments":{"path":"dream.go","content":"package main\n"}}`} {
		text, finish, calls := streamParts(t, post(fakeHandler(v), streamed))
		if text != "" || finish != "tool_calls" || len(calls) != 1 || calls[0].Name != "write" || calls[0].Arguments != `{"path": "dream.go", "content": "package main\n"}` {
			t.Fatal(text, finish, calls)
		}
	}
	mixed := "保存します\n" + raw
	text, finish, calls := streamParts(t, post(fakeHandler(mixed), streamed))
	if text != "保存します\n"+warning+raw || finish != "stop" || len(calls) != 0 {
		t.Fatal(text, finish, calls)
	}
	h := fakeHandler(raw)
	original := h.generate
	h.generate = func(ctx context.Context, r q4.Request, emit func(string)) (*q4.Result, error) {
		result, e := original(ctx, r, emit)
		result.EOG = false
		return result, e
	}
	text, finish, calls = streamParts(t, post(h, streamed))
	if text != warning+raw || finish != "length" || len(calls) != 0 {
		t.Fatal("truncated tool exposed", text, finish, calls)
	}
	for _, stream := range []string{"", `,"stream":true`} {
		w := post(fakeHandler("private prose"), ","+readWrite+`,"tool_choice":"required"`+stream)
		if strings.Contains(w.Body.String(), "private prose") || !strings.Contains(w.Body.String(), "required tool call") {
			t.Fatal(w)
		}
	}
	h = fakeHandler(`{"name":"read","arguments":{"path":"foo"}}`)
	h.dedicated = false
	if w := post(h, ","+readWrite); !strings.Contains(w.Body.String(), `"content":null`) || !strings.Contains(w.Body.String(), `"finish_reason":"tool_calls"`) {
		t.Fatal(w)
	}
}

func TestDraftAndGenerationFailure(t *testing.T) {
	for _, c := range []struct {
		dedicated bool
		limit     string
		want      int
	}{{true, "9", 1}, {true, "2", 0}, {false, "9", 0}} {
		h := fakeHandler("")
		h.dedicated = c.dedicated
		starts, closes, asks := 0, 0, 0
		h.draft = func() (q4.Drafter, func()) { starts++; return &worker{}, func() { closes++ } }
		h.generate = func(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
			asks++
			if (req.Drafter != nil) != (c.want > 0) {
				t.Fatal(req.Drafter)
			}
			return nil, errors.New("secret details")
		}
		w := post(h, `,"max_tokens":`+c.limit)
		if asks != 1 || starts != c.want || closes != starts || w.Code != 503 || strings.Contains(w.Body.String(), "secret details") {
			t.Fatal(asks, starts, closes, w)
		}
	}
}
func TestWaitAndCancellation(t *testing.T) {
	for _, cancelWaiter := range []bool{true, false} {
		h := fakeHandler("ok")
		h.keepalive = time.Millisecond
		h.busy <- struct{}{}
		h.dedicated = false
		if post(h, `,"stream":true`).Code != 409 {
			t.Fatal("standalone busy")
		}
		h.dedicated = true
		if post(h, "").Code != 409 {
			t.Fatal("nonstreaming busy")
		}
		var asks atomic.Int32
		original := h.generate
		h.generate = func(ctx context.Context, r q4.Request, emit func(string)) (*q4.Result, error) {
			asks.Add(1)
			return original(ctx, r, emit)
		}
		ctx, cancel := context.WithCancel(context.Background())
		req := postReq("{" + userRequest + `,"stream":true}`).WithContext(ctx)
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- serve(h, req) }()
		deadline := time.Now().Add(2 * time.Second)
		for len(h.wait) == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if len(h.wait) == 0 {
			cancel()
			t.Fatal("waiter did not start")
		}
		if post(h, `,"stream":true`).Code != 409 {
			cancel()
			t.Fatal("second waiter accepted")
		}
		if cancelWaiter {
			cancel()
		}
		<-h.busy
		select {
		case w := <-done:
			cancel()
			if len(h.wait) != 0 || len(h.busy) != 0 {
				t.Fatal("leaked slot")
			}
			if cancelWaiter && asks.Load() != 0 || !cancelWaiter && (asks.Load() != 1 || !strings.Contains(w.Body.String(), "[DONE]")) {
				t.Fatal(asks.Load(), w)
			}
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("waiter hung")
		}
	}
}
func TestDisconnectDrainsAndDiscards(t *testing.T) {
	h := fakeHandler("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var log []string
	h.track = &tracker{slots: 2, suffix: []int{3}, path: "unused", clear: func() error { log = append(log, "clear"); return nil }}
	h.generate = func(_ context.Context, r q4.Request, emit func(string)) (*q4.Result, error) {
		if r.Session == nil {
			t.Fatal("expected reservation")
		}
		emit("first")
		cancel()
		emit("last")
		if post(h, "").Code != 409 {
			t.Fatal("busy slot lost")
		}
		log = append(log, "drained")
		return &q4.Result{Tokens: make([]q4.Prediction, 2), EOG: true}, nil
	}
	req := postReq("{" + userRequest + `,"stream":true}`).WithContext(ctx)
	req.Header.Set("X-Opencode-Session", "ses_abcdefgh")
	w := serve(h, req)
	if strings.Join(log, ",") != "drained,clear" || strings.Contains(w.Body.String(), "last") || h.track.scope != "" {
		t.Fatal(log, w)
	}
}
func TestChunkedAndSizedBodies(t *testing.T) {
	h := fakeHandler("ok")
	h.dedicated = false
	raw := "{" + userRequest + "}"
	for _, size := range []int{len(raw), 1 << 20, (1 << 20) + 1} {
		req := postReq(raw + strings.Repeat(" ", size-len(raw)))
		req.TransferEncoding = []string{"chunked"}
		req.ContentLength = -1
		w := serve(h, req)
		if size <= 1<<20 && w.Code != 200 || size > 1<<20 && (w.Code != 400 || !strings.Contains(w.Body.String(), "1 MiB")) {
			t.Fatalf("body length %d, status %d", size, w.Code)
		}
	}
	req := postReq(raw)
	req.ContentLength++
	if serve(h, req).Code != 400 {
		t.Fatal("accepted truncated body")
	}
}
