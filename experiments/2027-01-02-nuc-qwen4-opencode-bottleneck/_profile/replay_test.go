package chat

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const jsonFence = "\x60\x60\x60json"

// A one-sided diagnostic, not a streaming tool parser. A partial string or
// malformed write can still turn into an action. Only record a contradiction
// that no suffix could resolve in this schema. parseObject rejects duplicate keys.
// The write recovery regexp requires the literal name "write" as the first key.
func contradiction(s schema, p string) string {
	p = strings.TrimSpace(p)
	for _, op := range []string{"<tool_call>", jsonFence} {
		if strings.HasPrefix(p, op) {
			p = strings.TrimSpace(p[len(op):])
		}
		if strings.HasPrefix(op, p) {
			return ""
		}
	}
	if !strings.HasPrefix(p, "{") {
		return ""
	}
	d := json.NewDecoder(strings.NewReader(p))
	d.UseNumber()
	if _, err := d.Token(); err != nil {
		return ""
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if !ok || err != nil {
			return ""
		}
		if seen[key] {
			return "duplicate-key"
		}
		seen[key] = true
		if key != "name" && key != "arguments" {
			return "unknown-key"
		}
		if key == "name" {
			tok, err := d.Token()
			if err != nil {
				return ""
			}
			name, isString := tok.(string)
			if !isString {
				return "non-string-name"
			}
			// Includes the recovery path and possible warning.
			if name == "write" {
				return ""
			}
			if s.find(name) == nil {
				return "unknown-name"
			}
		} else {
			var value json.RawMessage
			if d.Decode(&value) != nil {
				return ""
			}
		}
	}
	if end, err := d.Token(); err == nil && end == json.Delim('}') {
		if len(seen) != 2 {
			return "missing-key"
		}
		if strings.HasPrefix(strings.TrimSpace(p[d.InputOffset():]), "{") {
			return "extra-object"
		}
	}
	return ""
}

func TestBottleneckReject(t *testing.T) {
	s := publicSchema(t, benchRoot(t))
	for _, p := range []string{
		`{"name":"read","arguments":{"path":"x"}}`,
		`{"arguments":"{\"path\":\"x\"}","name":"read"}`,
		"<tool_call>" + jsonFence + "\n" + `{"name":"read","arguments":{"path":"x"}}` + "\n\x60\x60\x60</tool_call>",
		`{"name":"\u0077rite","arguments":{"path":"x","content":"a"}}`,
		`{"name":"write","arguments":{"path":"x.go","content":"import "fmt"\n"}}`,
		"<write>\nx.go\nabc\n</write>",
	} {
		if s.parse(p, true) == nil {
			t.Fatal("bad positive control")
		}
		for i := 0; i <= len(p); i++ {
			if x := contradiction(s, p[:i]); x != "" {
				t.Fatal("rejected a prefix of a valid tool call", i, x)
			}
		}
	}
	for p, why := range map[string]string{`{"name":"noSuch"`: "unknown-name", `{"wrongKey"`: "unknown-key", `{"name":"rea`: "", `{"name":"read","name"`: "duplicate-key", `{"arguments":{},"name":"x"`: "unknown-name", `{"name":"read"}`: "missing-key", `{"name":"write","arguments":{`: ""} {
		if got := contradiction(s, p); got != why {
			t.Fatal(got, why)
		}
	}
}

type delivery struct {
	Kind     string  `json:"kind"`
	Reason   string  `json:"contradiction,omitempty"`
	Proof    int     `json:"proof_at,omitempty"`
	Marker   int     `json:"marker_at"`
	First    int     `json:"first_body_at"`
	Deferred bool    `json:"deferred"`
	Call     bool    `json:"tool_call"`
	Warning  bool    `json:"warning"`
	JSON     bool    `json:"json"`
	ProofS   float64 `json:"proof_s,omitempty"`
	MarkerS  float64 `json:"marker_s"`
	FirstS   float64 `json:"body_s"`
}

func (f *fixtures) replay(x benchInput, r *q4.Result) (delivery, string, error) {
	var record delivery
	clock := timings{}
	response := newResponse(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), &completion{ids: x.ids, stream: true, tools: f.tools}, &handler{fast: true, dedicated: true, keepalive: 10 * time.Second}, &clock)
	response.start()
	var buf strings.Builder
	renderer := q4.Renderer{Emit: func(text string) { buf.WriteString(text); response.emit(text) }}
	for i, p := range r.Tokens[:r.Visible()] {
		renderer.Push(f.vocab.Pieces[p.ID])
		text := buf.String()
		if !clock.displayed.IsZero() && record.First == 0 {
			record.First = i + 1
			record.FirstS = r.Times[i]
		}
		if record.Marker == 0 && strings.Contains(text, "def") {
			record.Marker = i + 1
			record.MarkerS = r.Times[i]
		}
		if !response.plain && record.Proof == 0 {
			if reason := contradiction(f.tools, text); reason != "" {
				record.Proof = i + 1
				record.ProofS = r.Times[i]
				record.Reason = reason
			}
		}
	}
	renderer.Finish()
	text := buf.String()
	record.Kind = "plain"
	for _, op := range []struct{ match, kind string }{{"{", "object"}, {"<tool_call>", "tag"}, {"<write>", "write"}, {jsonFence, "json-fence"}, {"\x60\x60\x60", "fence"}} {
		if strings.HasPrefix(strings.TrimSpace(text), op.match) {
			record.Kind = op.kind
			break
		}
	}
	record.JSON = json.Valid([]byte(text))
	record.Deferred = clock.displayed.IsZero()
	record.Call = !response.plain && r.EOG && f.tools.parse(response.pending.String(), true) != nil
	record.Warning = !record.Call && unsaved.MatchString(response.pending.String())
	if !response.finish(r) || clock.displayed.IsZero() || (record.Call && record.Proof != 0) {
		return record, "", errors.New("replay failed")
	}
	if record.Deferred {
		record.First = len(r.Times)
		record.FirstS = r.Times[len(r.Times)-1]
	}
	return record, text, nil
}
