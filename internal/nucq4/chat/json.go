// Package chat adapts a resident NUC to local Chat Completions clients.
// Only the client (e.g. OpenCode) can authorize and execute a proposed tool.
package chat

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Preserve request order for tool schema, assistant history and the pinned
// public checkpoint. Sorting keys changes both the prompt and its token IDs.
type object struct {
	keys   []string
	fields map[string]any
}

func (o *object) get(k string) any {
	if o == nil {
		return nil
	}
	return o.fields[k]
}
func (o *object) str(k string) string  { v, _ := o.get(k).(string); return v }
func (o *object) obj(k string) *object { v, _ := o.get(k).(*object); return v }
func (o *object) has(k string) bool {
	if o == nil {
		return false
	}
	_, ok := o.fields[k]
	return ok
}
func (o *object) set(k string, v any) {
	if !o.has(k) {
		o.keys = append(o.keys, k)
	}
	o.fields[k] = v
}

var errJSON = errors.New("invalid JSON")

func parseObject(data []byte) (*object, error) {
	if !utf8.Valid(data) {
		return nil, errJSON
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := nextValue(d, 0)
	o, ok := value.(*object)
	if err != nil || !ok {
		return nil, errJSON
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, errJSON
	}
	return o, nil
}
func nextValue(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, errJSON
	}
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		o := &object{fields: make(map[string]any)}
		for d.More() {
			key, e := d.Token()
			k, ok := key.(string)
			if e != nil || !ok || o.has(k) {
				return nil, errJSON
			}
			v, e := nextValue(d, depth+1)
			if e != nil {
				return nil, e
			}
			o.set(k, v)
		}
		_, err = d.Token()
		return o, err
	case json.Delim('['):
		var a []any
		for d.More() {
			v, e := nextValue(d, depth+1)
			if e != nil {
				return nil, e
			}
			a = append(a, v)
		}
		_, err = d.Token()
		return a, err
	}
	return tok, nil
}

// Match the spacing used when the guest's input template was calibrated.
func formatJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	var write func(any)
	write = func(v any) {
		switch x := v.(type) {
		case *object:
			b.WriteByte('{')
			for i, k := range x.keys {
				if i != 0 {
					b.WriteString(", ")
				}
				write(k)
				b.WriteString(": ")
				write(x.fields[k])
			}
			b.WriteByte('}')
		case []any:
			b.WriteByte('[')
			for i, e := range x {
				if i != 0 {
					b.WriteString(", ")
				}
				write(e)
			}
			b.WriteByte(']')
		default:
			// Only scalar values from json.Decoder reach here.
			if enc.Encode(x) == nil {
				b.Truncate(b.Len() - 1)
			}
		}
	}
	write(v)
	return b.String()
}

func integer(v any) bool {
	n, ok := v.(json.Number)
	return ok && !strings.ContainsAny(n.String(), ".Ee")
}

func normalizeCall(o *object) {
	if raw, ok := o.get("arguments").(string); ok {
		if args, err := parseObject([]byte(raw)); err == nil {
			o.set("arguments", args)
		}
	}
}
