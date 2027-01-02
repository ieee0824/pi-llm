package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const warning = "書き込み要求を解釈できず、OpenCodeに渡せませんでした。この応答では保存されていません。\n\n"

type data = map[string]any

func reply(w http.ResponseWriter, status int, payload any) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(payload)
}
func fail(w http.ResponseWriter, status int, msg string) {
	_ = reply(w, status, data{"error": data{"type": "invalid_request_error", "message": msg}})
}

// This object is driven by one handler, including progress callbacks from
// the synchronous NUC decoder. A failed HTTP write never cancels a sent ASK.
type response struct {
	w                                 http.ResponseWriter
	ctx                               context.Context
	clock                             *timings
	id                                string
	created                           int64
	dedicated, live                   bool
	started, lost                     bool
	last                              time.Time
	keepalive                         time.Duration
	c                                 *completion
	probing, plain, lineStart, warned bool
	answer                            *strings.Builder
	pending                           strings.Builder
}

func newResponse(w http.ResponseWriter, r *http.Request, c *completion, h *handler, t *timings) *response {
	live := h.dedicated && c.stream
	s := &response{w: w, ctx: r.Context(), clock: t, id: "chatcmpl-" + randomID(8), created: time.Now().Unix(),
		dedicated: h.dedicated, live: live, keepalive: h.keepalive, c: c, lineStart: true,
		probing: live && len(c.tools.tools) > 0 && h.fast && !c.tools.required}
	if live && h.idle != nil {
		s.answer = new(strings.Builder)
	}
	return s
}
func (s *response) disconnected() bool { return s.lost || s.ctx.Err() != nil }
func (s *response) write(b []byte) {
	if s.disconnected() {
		return
	}
	rc := http.NewResponseController(s.w)
	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
	_, err := s.w.Write(b)
	if err != nil || rc.Flush() != nil {
		s.lost = true
	}
	_ = rc.SetWriteDeadline(time.Time{})
	s.last = time.Now()
}
func (s *response) event(payload data) {
	if s.disconnected() {
		return
	}
	b, err := json.Marshal(payload)
	if err != nil {
		s.lost = true
		return
	}
	s.write(append(append([]byte("data: "), b...), '\n', '\n'))
}
func (s *response) envelope(choices []data) data {
	kind := "chat.completion"
	if s.c.stream {
		kind += ".chunk"
	}
	return data{"id": s.id, "model": Model, "created": s.created, "object": kind, "choices": choices}
}
func (s *response) chunk(delta data, finish any) {
	s.event(s.envelope([]data{{"index": 0, "delta": delta, "finish_reason": finish}}))
	if text, ok := delta["content"].(string); ok && s.answer != nil {
		s.answer.WriteString(text)
	}
	if s.clock.displayed.IsZero() && (delta["content"] != nil || delta["tool_calls"] != nil) {
		s.clock.displayed = s.last
	}
}
func (s *response) start() {
	if s.started {
		return
	}
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.Header().Set("Cache-Control", "no-store")
	s.started = true
	s.chunk(data{"role": "assistant"}, nil)
}
func (s *response) heartbeat() {
	if s.live && time.Since(s.last) >= s.keepalive {
		s.chunk(data{}, nil)
	}
}
func (s *response) failure(code int, msg string) {
	if s.disconnected() {
		return
	}
	if s.started {
		s.event(data{"error": data{"message": msg}})
	} else {
		fail(s.w, code, msg)
	}
}

// Once any prose is visible, a later proposal can never become an action.
func (s *response) emit(text string) {
	if s.disconnected() {
		return
	}
	if text == "" {
		s.heartbeat()
		return
	}
	if s.probing {
		s.pending.WriteString(text)
		if s.c.tools.possibleCall(s.pending.String()) {
			s.heartbeat()
			return
		}
		s.probing, s.plain = false, true
		text = s.pending.String()
		s.pending.Reset()
		if strings.HasPrefix(strings.TrimLeftFunc(text, unicode.IsSpace), tagOpen) {
			// For example <tool_call><function=write> is not our JSON protocol.
			// Do not run it or let the visible answer imply that a file was saved.
			s.warned = true
			text = unhandled + text
		}
	} else if !s.c.stream || len(s.c.tools.tools) > 0 && !s.plain {
		s.pending.WriteString(text)
		s.heartbeat()
		return
	}
	if s.plain && !s.warned && s.c.tools.find("write") != nil {
		text = s.prose(text)
	}
	if text != "" {
		s.start()
		s.chunk(data{"content": text}, nil)
	} else {
		s.heartbeat()
	}
}

func (s *response) prose(text string) string {
	if s.pending.Len() > 0 {
		text = s.pending.String() + text
		s.pending.Reset()
	}
	for i, r := range text {
		if s.lineStart && (r == '{' || r == '<') {
			tail := text[i:]
			if startsWrite(tail) {
				s.warned = true
				return text[:i] + warning + tail
			}
			if possibleWrite(tail) {
				s.pending.WriteString(tail)
				return text[:i]
			}
		}
		if r == '\n' {
			s.lineStart = true
		} else if !unicode.IsSpace(r) {
			s.lineStart = false
		}
	}
	return text
}

func (s *response) finish(r *q4.Result) bool {
	if s.disconnected() {
		return false
	}
	finish := "length"
	if r.EOG {
		finish = "stop"
	}
	text := s.pending.String()
	var fn *function
	tools := s.c.tools
	if len(tools.tools) > 0 && !s.plain && r.EOG {
		fn = tools.parse(text, s.dedicated)
	}
	if fn == nil && tools.required {
		s.failure(400, "NUC did not produce a valid required tool call")
		return false
	}
	if fn == nil && s.probing && strings.HasPrefix(strings.TrimSpace(text), tagOpen) {
		text = unhandled + text
	} else if fn == nil && s.dedicated && tools.find("write") != nil && unsaved.MatchString(text) {
		text = warning + text
	}
	count, n := len(r.Tokens), len(s.c.ids)
	usage := data{"prompt_tokens": n, "completion_tokens": count, "total_tokens": n + count}
	var call data
	if fn != nil {
		finish = "tool_calls"
		call = data{"id": "call_" + randomID(8), "type": "function", "function": fn}
	}
	if s.c.stream {
		if fn != nil {
			s.start()
			call["index"] = 0
			s.chunk(data{"tool_calls": []data{call}}, nil)
		} else if text != "" {
			s.start()
			s.chunk(data{"content": text}, nil)
		}
		if !s.started {
			s.failure(400, "NUC returned no text")
			return false
		}
		s.chunk(data{}, finish)
		last := s.envelope([]data{})
		last["usage"] = usage
		s.event(last)
		s.write([]byte("data: [DONE]\n\n"))
	} else {
		msg := data{"role": "assistant", "content": text}
		if fn != nil {
			msg["content"] = nil
			msg["tool_calls"] = []data{call}
		}
		payload := s.envelope([]data{{"index": 0, "message": msg, "finish_reason": finish}})
		payload["usage"] = usage
		if reply(s.w, 200, payload) != nil {
			s.lost = true
		}
		s.clock.displayed = time.Now()
	}
	return !s.disconnected()
}
