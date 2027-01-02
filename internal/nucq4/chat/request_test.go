package chat

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const userRequest = `"model":"qwen4-35b-a3b","messages":[{"role":"user","content":"314"}]`
const readTool = `{"type":"function","function":{"name":"read","parameters":{"properties":{"path":{"type":"string"},"limit":{"type":"integer"}},"required":["path"]}}}`
const writeTool = `{"type":"function","function":{"name":"write","parameters":{"properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}}}`
const readWrite = `"tools":[` + readTool + `,` + writeTool + `]`

func objectFor(t *testing.T, raw string) *object {
	t.Helper()
	o, err := parseObject([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return o
}
func requestFor(t *testing.T, fields string, dedicated, fast bool) *completion {
	t.Helper()
	c, err := prepare(objectFor(t, "{"+fields+"}"), q4.CurrentLimits, dedicated, fast)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestPrompt(t *testing.T) {
	fields := `"model":"qwen4-35b-a3b","max_tokens":4096,"messages":[
 {"role":"system","content":"machine paths"},
 {"role":"user","content":"314"},
 {"role":"assistant","content":"OK"},
 {"role":"user","content":[{"type":"text","text":"何番？"}]}]`
	c := requestFor(t, fields, true, true)
	if c.prompt(-1) != guide+"\nuser: 314\nassistant: OK\nuser: 何番？" || c.limit != 1024 {
		t.Fatal(c.prompt(-1), c.limit)
	}
	s := requestFor(t, fields+`,"max_completion_tokens":6,`+readWrite, false, true)
	if s.limit != 6 || !strings.Contains(s.prompt(-1), "\nsystem: machine paths") || strings.Contains(s.guide, "<write>") || strings.Contains(s.guide, "project root (.)") {
		t.Fatal(s.prompt(-1))
	}
	c = requestFor(t, fields+","+readWrite, true, true)
	if strings.Contains(c.prompt(-1), "machine paths") || !strings.HasPrefix(c.guide, "Reply briefly") || !strings.Contains(c.guide, "read(path:string,limit?:integer)\nwrite(path:string,content:string)\nFor write only, use raw text instead of JSON.") {
		t.Fatal(c.guide)
	}
	full := requestFor(t, fields+","+readWrite, true, false)
	if !strings.Contains(full.guide, "project root (.)") || !strings.Contains(full.guide, "<write>") || full.guide == c.guide {
		t.Fatal(full.guide)
	}
}
func TestNormalizeHistoryAndOrder(t *testing.T) {
	c := requestFor(t, `"model":"qwen4-35b-a3b","messages":[{"role":"assistant","tool_calls":[{"function":{"name":"read","arguments":"{\"path\":\"README.md\",\"limit\":80}"}}]},{"role":"tool","content":"<>日本語"}]`, true, true)
	want := guide + `
assistant call: {"name": "read", "arguments": {"path": "README.md", "limit": 80}}
tool: <>日本語`
	if c.prompt(-1) != want {
		t.Fatalf("got %q want %q", c.prompt(-1), want)
	}
	if v := formatJSON(objectFor(t, `{"z": 1, "é": [null, 1.3, {"x":"<a>&"}, false]}`)); v != `{"z": 1, "é": [null, 1.3, {"x": "<a>&"}, false]}` {
		t.Fatal(v)
	}
}
func TestInvalidBody(t *testing.T) {
	for _, raw := range []string{"", `{}{}`, `{"a":true,"a":false}`, `{"x":1}#`, `[]`, "{\"a\":" + strings.Repeat("[", 65) + "1" + strings.Repeat("]", 65) + "}"} {
		if _, err := parseObject([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, extra := range []string{`"n":2`, `"functions":[{}]`, `"max_tokens":"3"`, `"max_tokens":true`, `"max_tokens":5.5`, `"max_tokens":0`, `"tools":["write"]`, `"tools":[` + readTool + "," + readTool + "]", `"tool_choice":"required"`, `"tool_choice":{"type":"function","function":{"name":"read"}}`, `"tools":[{"type":"function","function":{"name":"x","parameters":{"required":["path"]}}}]`} {
		if _, err := prepare(objectFor(t, "{"+userRequest+","+extra+"}"), q4.CurrentLimits, true, true); err == nil {
			t.Error("accepted", extra)
		}
	}
	for _, msg := range []string{`[]`, `[{"role":"user","content":[{"type":"image"}]}]`, `[{"role":"assistant","content":"end"}]`, `[{"role":"unknown","content":"x"}]`} {
		if _, err := prepare(objectFor(t, `{"model":"qwen4-35b-a3b","messages":`+msg+"}"), q4.CurrentLimits, true, true); err == nil {
			t.Error("accepted", msg)
		}
	}
}
func TestBudget(t *testing.T) {
	f := `"model":"qwen4-35b-a3b","messages":[{"role":"user","content":"日本語の依頼"},{"role":"tool","content":"x"},{"role":"tool","content":"` + strings.Repeat("前", 400) + `"},{"role":"tool","content":"` + strings.Repeat("今", 700) + `"}]`
	limits := q4.Limits{Context: 560, Output: 80}
	var attempts int
	encode := func(s string, _ int) ([]int, error) {
		attempts++
		if !utf8.ValidString(s) || !strings.Contains(s, "user: 日本語の依頼") {
			t.Fatal("lost instructions")
		}
		return make([]int, utf8.RuneCountInString(s)), nil
	}
	c := requestFor(t, f, true, true)
	c.limit = 80
	if err := c.encode(limits, encode); err != nil || len(c.ids) > 481 || len(c.ids) < 477 || attempts > 11 {
		t.Fatal(err, len(c.ids), attempts)
	}
	p := c.prompt(101)
	if strings.Count(p, "今") != 75 || strings.Count(p, "前") != 25 || !strings.Contains(p, "tool: x") || strings.Count(p, "[tool output truncated]") != 2 {
		t.Fatal(p)
	}
	c = requestFor(t, f, false, true)
	if err := c.encode(limits, encode); !errors.Is(err, q4.ErrBounds) {
		t.Fatal(err)
	}
	encode = func(string, int) ([]int, error) { return make([]int, 550), nil }
	c = requestFor(t, userRequest, true, true)
	if err := c.encode(limits, encode); err != nil || c.limit != 11 {
		t.Fatal(err, c.limit)
	}
	c = requestFor(t, userRequest+`,"max_tokens":12`, true, true)
	if err := c.encode(limits, encode); !errors.Is(err, q4.ErrBounds) {
		t.Fatal(err)
	}
}

func TestCalls(t *testing.T) {
	s := requestFor(t, userRequest+","+readWrite, true, true).tools
	for _, raw := range []string{`{"name":"read","arguments":"{\"path\":\"README.md\",\"limit\":80}"}`, `<tool_call>{"name":"read","arguments":{"path":"README.md","limit":80}}</tool_call>`, "\x60\x60\x60json\n" + `{"name":"read","arguments":{"path":"README.md","limit":80}}` + "\n\x60\x60\x60"} {
		f := s.parse(raw, true)
		if f == nil || f.Name != "read" || f.Arguments != `{"path": "README.md", "limit": 80}` {
			t.Fatal(raw, f)
		}
	}
	for _, raw := range []string{`{"name":"shell","arguments":{}}`, `{"name":"read","arguments":{}}`, `{"name":"read","arguments":{"path":"x","limit":true}}`, `{"name":"read","arguments":{"path":"x","unknown":2}}`, `{"name":"read","arguments":{"path":"a","path":"b"}}`, `example {"name":"read","arguments":{"path":"x"}}`} {
		if f := s.parse(raw, true); f != nil {
			t.Fatal("accepted", raw)
		}
	}
	required := requestFor(t, userRequest+","+readWrite+`,"tool_choice":{"type":"function","function":{"name":"read"}}`, true, true)
	if !required.tools.required || len(required.tools.tools) != 1 || required.tools.find("write") != nil {
		t.Fatal(required.guide)
	}
	if len(requestFor(t, userRequest+","+readWrite+`,"tool_choice":"none"`, true, true).tools.tools) != 0 {
		t.Fatal("disabled calls")
	}
}
func TestWriteRecovery(t *testing.T) {
	code := "package main\nimport \"fmt\"\nvar words = []string{\"dream\", \"dreamer\", \"erase\"}\nfunc main(){\n\tfmt.Println(\"YES\")\n}\n"
	for _, key := range []string{"path", "filePath"} {
		s := requestFor(t, userRequest+`,"tools":[`+strings.ReplaceAll(writeTool, `"path"`, `"`+key+`"`)+"]", true, true).tools
		line := `{"name":"write","arguments":{"` + key + `":"dream_checker.go","content":"` + strings.NewReplacer("\n", `\n`, "\t", `\t`).Replace(code) + `"}}`
		raw := "<write>\ndream_checker.go\n" + code + "</write>"
		note := "\n\n修正版を出力しました。変更点：\n\n- sort を削除\n\ngo run dream_checker.go"
		for _, v := range []string{line, line + note, raw} {
			if s.parse(v, false) != nil {
				t.Fatal("standalone accepted recovery")
			}
			f := s.parse(v, true)
			var args map[string]string
			if f == nil || f.Name != "write" || json.Unmarshal([]byte(f.Arguments), &args) != nil || args["content"] != code || args[key] != "dream_checker.go" {
				t.Fatal(v, f)
			}
		}
		for _, bad := range []string{"example " + line, line + "\nexample", line + note + "\n" + line, line[:len(line)-1], strings.Replace(line, "dream_checker", "../dream_checker", 1), line[:len(line)-2] + `,"path":"other.go"}}`, raw + raw, raw + " prose", "<write>\n\nx\n</write>", "<write>\nx\n\x60\x60\x60go\nx\n\x60\x60\x60\n</write>"} {
			if f := s.parse(bad, true); f != nil {
				t.Fatal("accepted", bad)
			}
		}
	}
}
