package chat

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type generator func(context.Context, q4.Request, func(string)) (*q4.Result, error)
type handler struct {
	auth            []byte
	dedicated, fast bool
	limits          q4.Limits
	encode          encoder
	generate        generator
	track           *tracker
	idle            *idlePrep
	draft           func() (q4.Drafter, func())
	busy, wait      chan struct{}
	keepalive       time.Duration
}

func newHandler(key string, limits q4.Limits, encode encoder, generate generator) *handler {
	return &handler{auth: []byte("Bearer " + key), limits: limits, encode: encode, generate: generate,
		busy: make(chan struct{}, 1), wait: make(chan struct{}, 1), keepalive: 10 * time.Second}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	models := r.Method == http.MethodGet && r.URL.Path == "/v1/models"
	if !models && (r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions") {
		fail(w, 404, "Unknown endpoint")
		return
	}
	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || subtle.ConstantTimeCompare([]byte(auth[0]), h.auth) != 1 {
		fail(w, 401, "Unauthorized")
		return
	}
	if models {
		_ = reply(w, 200, data{"object": "list", "data": []data{{"id": Model, "object": "model", "owned_by": "nuc", "created": 0}}})
		return
	}

	// Only a private streaming client may queue, and then only one request.
	// No client can preempt a generation currently being drained.
	var owner, queued bool
	select {
	case h.busy <- struct{}{}:
		owner = true
	default:
		if !h.dedicated {
			fail(w, 409, q4.ErrBusy.Error())
			return
		}
		select {
		case h.wait <- struct{}{}:
			queued = true
		default:
			fail(w, 409, q4.ErrBusy.Error())
			return
		}
	}
	defer func() {
		if queued {
			<-h.wait
		}
		if owner {
			<-h.busy
		}
	}()
	clock := timings{received: time.Now()}
	// Stop new idle work before tokenization. An already-sent step can
	// drain in parallel with reading and encoding the new request.
	idleDone := h.idle.interrupt()
	c, err := h.read(r)
	if err == nil {
		if e := c.encode(h.limits, h.encode); e != nil {
			if !errors.Is(e, q4.ErrBounds) {
				fail(w, 500, "Macの語彙ファイルを確認してください。")
				return
			}
			err = e
		}
	}
	if err != nil {
		if errors.Is(err, q4.ErrBounds) {
			n := h.limits.Context
			fail(w, 400, fmt.Sprintf("NUCの文脈上限は%d,%03d位置です。/new で新しい会話を開始し、入力を短くしてください。", n/1000, n%1000))
		} else {
			fail(w, 400, err.Error())
		}
		return
	}
	clock.encoded = time.Now()
	s := newResponse(w, r, c, h, &clock)
	if !owner && !s.live {
		fail(w, 409, q4.ErrBusy.Error())
		return
	}
	if s.live {
		s.start()
	}
	if queued {
		timer := time.NewTicker(h.keepalive)
		defer timer.Stop()
		for !owner && !s.disconnected() {
			select {
			case <-r.Context().Done():
				return
			case h.busy <- struct{}{}:
				owner = true
			case <-timer.C:
				s.heartbeat()
			}
		}
		<-h.wait
		queued = false
	}
	if idleDone != nil {
		timer := time.NewTicker(h.keepalive)
		defer timer.Stop()
		for idleDone != nil {
			select {
			case <-r.Context().Done():
				return
			case <-idleDone:
				idleDone = nil
			case <-timer.C:
				s.heartbeat()
			}
		}
	}
	if s.disconnected() {
		return
	}
	clock.ready = time.Now()
	req := q4.Request{IDs: c.ids, Limit: c.limit, Progress: s.heartbeat}
	var success bool
	if h.dedicated && h.track != nil {
		defer func() {
			if !success {
				h.track.discard()
			}
		}()
		req.Session, err = h.track.begin(r.Header, c.ids)
	}
	var result *q4.Result
	if err == nil {
		if s.disconnected() {
			return
		}
		result, err = h.run(r.Context(), req, s.emit)
	}
	if err == nil && h.dedicated && h.track != nil {
		err = h.track.accept(c.ids, result)
	}
	if err != nil {
		// Do not print requests, unfiltered guest messages or session IDs.
		fmt.Fprintf(os.Stderr, "NUC: generation failed (%T)\n", err)
		s.failure(503, "NUCとの接続を確認してください。ほかのNUCクライアントは終了してください。")
		return
	}
	success = s.finish(result)
	if success && h.dedicated && h.track != nil {
		h.track.log(result, clock)
		h.scheduleIdle(s, result)
	}
}

func (h *handler) read(r *http.Request) (*completion, error) {
	// net/http gives chunked requests an unknown length. Enforce the
	// same byte limit after decoding the chunks, before parsing JSON.
	const maxBody = 1 << 20
	if r.ContentLength == 0 || r.ContentLength < -1 {
		return nil, errJSON
	}
	tooLarge := errors.New("request body exceeds 1 MiB")
	if r.ContentLength > maxBody {
		return nil, tooLarge
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if len(raw) > maxBody {
		return nil, tooLarge
	}
	if err != nil || r.ContentLength >= 0 && int64(len(raw)) != r.ContentLength {
		return nil, errJSON
	}
	body, err := parseObject(raw)
	if err != nil {
		return nil, err
	}
	return prepare(body, h.limits, h.dedicated, h.fast)
}
func (h *handler) run(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
	if h.dedicated && h.draft != nil && req.Limit >= 3 {
		d, closeDraft := h.draft()
		defer closeDraft()
		req.Drafter = d
	}
	return h.generate(ctx, req, emit)
}
