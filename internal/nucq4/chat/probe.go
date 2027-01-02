package chat

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode"
)

const (
	tagOpen   = "<tool_call>"
	tagClose  = "</tool_call>"
	fence     = "\x60\x60\x60"
	jsonOpen  = fence + "json"
	unhandled = "ツール要求の形式を解釈できません。OpenCodeには渡していないため、操作もファイルの保存も行われていません。\n\n"
)

// This check can only rule OUT a call. The complete parser still decides
// whether to propose one, and only after EOG. Keep the wrapper order and
// whitespace handling in sync with schema.parse.
func (s schema) possibleCall(p string) bool {
	p = strings.TrimLeftFunc(p, unicode.IsSpace)
	if p == "" {
		return true
	}
	writeKey := s.writeKey()
	if writeKey != "" {
		const raw = "<write>\n"
		if strings.HasPrefix(raw, p) {
			return true
		}
		if tail, ok := strings.CutPrefix(p, raw); ok {
			if strings.Contains(tail, "</write>") {
				// Only trailing whitespace can follow a complete raw write.
				return s.parse(p, true) != nil
			}
			if strings.Contains(tail, "<write>") || strings.ContainsRune(tail, 0) {
				return false
			}
			path, content, complete := strings.Cut(tail, "\n")
			return !complete || path != "" && path == strings.TrimSpace(path) &&
				!strings.HasPrefix(strings.TrimLeftFunc(content, unicode.IsSpace), fence)
		}
	}
	var closeTag, closeFence string
	if strings.HasPrefix(tagOpen, p) {
		return true
	}
	if rest, ok := strings.CutPrefix(p, tagOpen); ok {
		p = strings.TrimLeftFunc(rest, unicode.IsSpace)
		closeTag = tagClose
	}
	if strings.HasPrefix(jsonOpen, p) {
		return true
	}
	if rest, ok := strings.CutPrefix(p, jsonOpen); ok {
		p = strings.TrimLeftFunc(rest, unicode.IsSpace)
		closeFence = fence
	}
	if p == "" {
		return true
	}
	if p[0] != '{' {
		return false
	}
	// Avoid rescanning unbounded argument strings on every generated token.
	// An undecided long candidate will be checked once at completion.
	if len(p) > 8192 {
		return true
	}
	inside := strings.TrimLeft(p[1:], " \t\r\n\f")
	if inside == "" {
		return true
	}
	if inside[0] != '"' {
		return false
	}
	// recoverWrite accepts a literal leading write with malformed quotes
	// and some non-JSON whitespace. Protect it independently of the decoder.
	if writeKey != "" && literalWritePrefix(p, writeKey) {
		return true
	}
	d := json.NewDecoder(strings.NewReader(p))
	d.UseNumber()
	if _, err := d.Token(); err != nil {
		return true
	}
	var name, args bool
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return partialJSON(err, len(p))
		}
		switch key {
		case "name":
			if name {
				return false
			}
			name = true
			tok, err := d.Token()
			if err != nil {
				return partialJSON(err, len(p))
			}
			n, ok := tok.(string)
			if !ok || s.find(n) == nil {
				return false
			}
		case "arguments":
			if args {
				return false
			}
			args = true
			var value json.RawMessage
			if err := d.Decode(&value); err != nil {
				return partialJSON(err, len(p))
			}
			if len(value) == 0 || value[0] != '{' && value[0] != '"' {
				return false
			}
		default:
			return false
		}
	}
	if _, err := d.Token(); err != nil {
		return partialJSON(err, len(p))
	}
	end := d.InputOffset()
	if !name || !args || s.parse(p[:end], true) == nil {
		return false
	}
	tail := strings.TrimSpace(p[end:])
	for _, closing := range []string{closeFence, closeTag} {
		if closing == "" {
			continue
		}
		if strings.HasPrefix(closing, tail) {
			return true
		}
		next, ok := strings.CutPrefix(tail, closing)
		if !ok {
			return false
		}
		tail = strings.TrimSpace(next)
	}
	return tail == ""
}

func partialJSON(err error, n int) bool {
	// Depending on the Go JSON decoder, a prefix like "{" can also
	// produce a SyntaxError at the very end. Keep that byte undecided.
	var e *json.SyntaxError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.As(err, &e) && e.Offset >= int64(n)
}

func startsWrite(text string) bool {
	loc := unsaved.FindStringIndex(text)
	return loc != nil && loc[0] == 0
}

// In prose we are no longer looking for actions. Only delay a line long
// enough to decide whether it needs the existing unsaved-write warning.
func possibleWrite(p string) bool {
	return strings.HasPrefix("<write>", p) || literalWritePrefix(p, "")
}

// A malformed write can only be recovered in this fixed field order.
// Other field orders are still eligible for normal JSON parsing.
func literalWritePrefix(p, key string) bool {
	parts := []string{"{", `"name"`, ":", `"write"`}
	if key != "" {
		parts = append(parts, ",", `"arguments"`, ":", "{", `"`+key+`"`, ":", `"`)
	}
	for _, part := range parts {
		if strings.HasPrefix(part, p) {
			return true
		}
		rest, ok := strings.CutPrefix(p, part)
		if !ok {
			return false
		}
		p = strings.TrimLeft(rest, " \t\r\n\f")
	}
	return true
}
