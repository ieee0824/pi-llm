package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

// Additional exploration, separate from the first protocol. The only paths
// after a leading <tool_call> are an object and an optional JSON fence.
// A raw <write> would have to be at the very beginning of the reply.
func rejectTag(s schema, p string) string {
	x, yes := strings.CutPrefix(strings.TrimSpace(p), "<tool_call>")
	if !yes {
		return ""
	}
	x = strings.TrimSpace(x)
	if strings.HasPrefix(jsonFence, x) {
		return ""
	}
	x = strings.TrimSpace(strings.TrimPrefix(x, jsonFence))
	if x == "" {
		return ""
	}
	if !strings.HasPrefix(x, "{") {
		return "non-object"
	}
	if reason := contradiction(s, x); reason != "" {
		return reason
	}
	// A valid, complete object without the special literal write preamble
	// cannot be repaired by appending a suffix if the schema rejects it.
	d := json.NewDecoder(strings.NewReader(x))
	var raw json.RawMessage
	if d.Decode(&raw) == nil && s.parse(string(raw), true) == nil && !unsaved.Match(raw) {
		return "closed-invalid-object"
	}
	return ""
}

func TestBottleneckTags(t *testing.T) {
	s := publicSchema(t, benchRoot(t))
	for _, body := range []string{
		`{"name":"read","arguments":{"path":"x"}}`,
		`{"name":"write","arguments":{"path":"x.go","content":"import "fmt"\n"}}`,
		jsonFence + "\n" + `{"arguments":{"pattern":"x"},"name":"glob"}` + "\n\x60\x60\x60",
	} {
		p := "<tool_call>\n" + body + "\n</tool_call>"
		if s.parse(p, true) == nil {
			t.Fatal("invalid control")
		}
		for i := 0; i <= len(p); i++ {
			if reason := rejectTag(s, p[:i]); reason != "" {
				t.Fatal("early rejection", reason, i)
			}
		}
	}
	for _, p := range []string{"<function=x>", "not-json", "[]", jsonFence + "\n[", "{}"} {
		if rejectTag(s, "<tool_call>\n"+p) == "" {
			t.Fatal("missed negative control")
		}
	}
}

type tagDetails struct {
	Board      runRecord      `json:"trial"`
	Inner      string         `json:"inner"`
	CloseAt    int            `json:"close_at"`
	EndTag     bool           `json:"ends_with_close"`
	OpeningAt  int            `json:"opening_at"`
	Reason     string         `json:"rejected_by"`
	RejectedAt int            `json:"rejected_at"`
	RejectedS  float64        `json:"rejected_s"`
	NoBody     map[string]int `json:"inputs_without_previous_body"`
}

func (f *fixtures) inspect(r *q4.Result, details *tagDetails) {
	var text strings.Builder
	renderer := q4.Renderer{Emit: func(chunk string) { text.WriteString(chunk) }}
	for i, p := range r.Tokens[:r.Visible()] {
		renderer.Push(f.vocab.Pieces[p.ID])
		val := strings.TrimSpace(text.String())
		if details.OpeningAt == 0 && strings.HasPrefix(val, "<tool_call>") {
			details.OpeningAt = i + 1
		}
		if details.CloseAt == 0 && strings.Contains(val, "</tool_call>") {
			details.CloseAt = i + 1
		}
		if details.RejectedAt == 0 {
			if reason := rejectTag(f.tools, val); reason != "" {
				details.RejectedAt = i + 1
				details.Reason = reason
				details.RejectedS = r.Times[i]
			}
		}
	}
	renderer.Finish()
	val := strings.TrimSpace(text.String())
	details.EndTag = strings.HasSuffix(val, "</tool_call>")
	x := strings.TrimSpace(strings.TrimPrefix(val, "<tool_call>"))
	details.Inner = "other"
	for _, kind := range [][2]string{{"{", "object"}, {jsonFence, "json-fence"}, {"<function=", "function-tag"}, {"<write>", "write-tag"}, {"<", "other-tag"}, {"\x60\x60\x60", "other-fence"}, {"[", "array"}} {
		if strings.HasPrefix(x, kind[0]) {
			details.Inner = kind[1]
			break
		}
	}
}
func TestBottleneckTagReplay(t *testing.T) {
	if os.Getenv("NUC_BENCH_BOARD") != "direct" {
		t.Skip("requires exclusive access to the direct NUC")
	}
	f := benchFixtures(t)
	out := benchOutput(t)
	d := tagDetails{Board: runRecord{condition: condition{"sign", 1, "B", 0, 1024}}, NoBody: make(map[string]int)}
	f.observe = func(r *q4.Result) { f.inspect(r, &d) }
	b := q4.Board{Timeout: 80 * time.Second}
	err := b.With(context.Background(), func(q *q4.Channel, h q4.Hello) error {
		if err := benchReady(q, h); err != nil {
			return err
		}
		if _, err := f.runBoard(q, h, &d.Board); err != nil {
			return err
		}
		if d.Board.Delivery.Call || d.Board.Delivery.Warning || !d.Board.Delivery.Deferred || d.OpeningAt == 0 {
			return errors.New("different tag response")
		}
		return benchReady(q, h)
	})
	if err != nil {
		t.Fatal(err)
	}
	// Token count only. An empty assistant body is not sent to the model.
	for _, name := range []string{"rises", "sign"} {
		c := completion{guide: f.tools.prompt(true, true), limit: 1024, turns: []turn{{"user", questions[name][0]}, {"assistant", ""}, {"user", questions[name][1]}}}
		if err := c.encode(q4.CurrentLimits, f.vocab.Encode); err != nil {
			t.Fatal(err)
		}
		d.NoBody[name] = len(c.ids)
	}
	if err := json.NewEncoder(out).Encode(d); err != nil {
		t.Fatal(err)
	}
	if err := out.Sync(); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("inner=%s rejection=%d %s, marker=%d, closed=%d, ends=%t, no-body inputs=%v\n", d.Inner, d.RejectedAt, d.Reason, d.Board.Delivery.Marker, d.CloseAt, d.EndTag, d.NoBody)
}
