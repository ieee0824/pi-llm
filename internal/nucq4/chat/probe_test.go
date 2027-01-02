package chat

import (
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func streamProbe(t *testing.T) (*response, *httptest.ResponseRecorder) {
	t.Helper()
	c := requestFor(t, userRequest+","+readWrite+`,"stream":true`, true, true)
	w := httptest.NewRecorder()
	s := newResponse(w, postReq(""), c, fakeHandler(""), &timings{})
	s.start()
	return s, w
}

func TestToolPrefixes(t *testing.T) {
	read := `{"name":"read","arguments":{"path":"README.md","limit":80}}`
	examples := []string{
		read,
		`{"name":"write","arguments":{"content":"go","path":"x.go"}}`,
		`{"name":"write","arguments":"{\"path\":\"x.go\",\"content\":\"ok\"}"}`,
		"{\f" + `"name":"write","arguments":{"path":"x.go","content":"package main\nimport "fmt"\n"}}`,
		`{"name":"read","arguments":{"path":"x","limit":-20}}`,
		"<tool_call>\n" + `{"name":"write","arguments":{"path":"x","content":"😀"}}` + "\n</tool_call>",
		"　<tool_call>\n " + jsonOpen + "\n" + read + "\n" + fence + "\n</tool_call> ",
		`{"arguments":"{\"path\":\"a.go\"}","name":"\u0072ead"}`,
		`{"arguments":{"path":"日本語🌟.go"},"name":"read"}`,
		`{"name":"write","arguments":{"path":"x.go","content":"package main\nimport "fmt"\n"}}` + "\n修正しました。",
		"<write>\nx.go\npackage main\n</write>\n",
		`{"name":"write","arguments":{"path":"x.go","content":"` + strings.Repeat("x", 10000) + `"}}`,
	}
	for i, raw := range examples {
		s, w := streamProbe(t)
		fn := s.c.tools.parse(raw, true)
		if fn == nil {
			t.Fatal("invalid control", i)
		}
		for p := 0; p < len(raw); {
			_, width := utf8.DecodeRuneInString(raw[p:])
			if len(raw) > 8192 && p > 32 {
				width = min(500, len(raw)-p)
			}
			s.emit(raw[p : p+width])
			p += width
			if !s.clock.displayed.IsZero() || s.plain {
				t.Fatalf("proposal %d exposed at %d", i, p)
			}
		}
		if !s.finish(&q4.Result{EOG: true}) {
			t.Fatal("finish", i)
		}
		got, reason, calls := streamParts(t, w)
		if got != "" || reason != "tool_calls" || len(calls) != 1 || calls[0] != *fn {
			t.Fatal("call changed", i, got, reason, calls)
		}
	}
}

func TestImpossibleCallsReleaseImmediately(t *testing.T) {
	for _, tc := range []struct{ first, release, after, prefix string }{
		{"<tool_call>\n", "<", "function=write>\ndef snippet():\n</function></tool_call>", unhandled},
		{"<tool_call>", "\n[", "1,2]</tool_call>", unhandled},
		{jsonOpen + "\n{", `"score"`, ":3}\n" + fence, ""},
		{"{", `"name":"missing"`, `,"arguments":{}}`, ""},
		{`{"name":"read","arguments":{}`, "}", "\nextra", ""},
		{"{", "l", "et x = 1}", ""},
		{"{\n ", "1", ", 2, 3}", ""},
		{"<", "p>", "test</p>", ""},
		{"<write>\nx.go\n", fence, "go\npackage main\n" + fence + "\n</write>", warning},
		{"<write>\nx.go\nok\n</write>", "\nN", "ote", warning},
		{`{"name":"write"`, `,"unexpected"`, ":1}", warning},
		{`{"name":"write","arguments":{}`, "}", "\nMore", warning},
		{"\x60\x60\x60", "python", "\ndef main():\n    pass\n" + fence, ""},
	} {
		s, w := streamProbe(t)
		s.emit(tc.first)
		if !s.clock.displayed.IsZero() {
			t.Fatal("premature", tc.first)
		}
		s.emit(tc.release)
		if s.clock.displayed.IsZero() {
			t.Fatal("still buffered", tc.first, tc.release)
		}
		s.emit(tc.after)
		s.finish(&q4.Result{EOG: true})
		body, reason, calls := streamParts(t, w)
		if reason != "stop" || body != tc.prefix+tc.first+tc.release+tc.after || len(calls) != 0 {
			t.Fatal(body, reason, calls)
		}
	}
}

func TestProseAfterToolProbe(t *testing.T) {
	for _, raw := range []string{
		"A\n{\n  return n\n}\n<html>\n",
		"A\n<write>\nx.go\nnew\n</write>",
		"A\n" + `{"name":"write","arguments":{"path":"x.go","content":"x"}}`,
		"A\n{\n\"name\" :\n\"write\"",
		"A\n<",
	} {
		for split := 0; split <= len(raw); split++ {
			s, w := streamProbe(t)
			s.emit(raw[:split])
			s.emit(raw[split:])
			if s.pending.Len() > 1 {
				t.Fatalf("payload blocked at split %d: %q", split, s.pending.String())
			}
			s.finish(&q4.Result{EOG: true})
			got, reason, calls := streamParts(t, w)
			want := raw
			if unsaved.MatchString(raw) {
				want = "A\n" + warning + raw[2:]
			}
			if len(calls) > 0 || reason != "stop" || got != want {
				t.Fatalf("split %d got %q want %q", split, got, want)
			}
		}
	}
}

func FuzzPossibleTool(f *testing.F) {
	for _, x := range []string{`{"name":"read","arguments":{"path":"a"}}`, "<write>\na\nb\n</write>", "<tool_call>\n<function=write>", "{}"} {
		f.Add(x, uint16(4))
	}
	f.Fuzz(func(t *testing.T, p string, split uint16) {
		if len(p) > 20000 {
			return
		}
		s, _ := streamProbe(t)
		if s.c.tools.parse(p, true) == nil {
			return
		}
		i := int(split) % (len(p) + 1)
		// The renderer always emits complete runes.
		for i > 0 && i < len(p) && p[i]&0xc0 == 0x80 {
			i--
		}
		if !s.c.tools.possibleCall(p[:i]) || !s.c.tools.possibleCall(p) {
			t.Fatal("valid call lost")
		}
	})
}
