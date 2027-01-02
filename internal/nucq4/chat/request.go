package chat

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const Model = "qwen4-35b-a3b"

type turn struct{ role, text string }
type completion struct {
	tools            schema
	stream, explicit bool
	guide, input     string
	turns            []turn
	results          []int
	ids              []int
	limit            int
}

func prefix(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
func textPart(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case []any:
		parts := make([]string, len(x))
		for i, p := range x {
			m, _ := p.(*object)
			text, ok := m.get("text").(string)
			if !ok || m.str("type") != "text" {
				return "", errors.New("Text only.")
			}
			parts[i] = text
		}
		return strings.Join(parts, "\n"), nil
	}
	return "", errors.New("empty message")
}

func prepare(body *object, limits q4.Limits, dedicated, fast bool) (*completion, error) {
	if body.str("model") != Model {
		return nil, errors.New("unknown NUC model")
	}
	legacy, empty := body.get("functions").([]any)
	if body.has("n") && body.get("n") != json.Number("1") || body.get("functions") != nil && (!empty || len(legacy) > 0) {
		return nil, errors.New("Use tools and n=1.")
	}
	tools, err := schemaFor(body)
	if err != nil {
		return nil, err
	}
	c := &completion{tools: tools, stream: body.get("stream") == true, limit: limits.Output, guide: tools.prompt(dedicated, fast)}
	for _, k := range []string{"max_completion_tokens", "max_tokens"} {
		if !body.has(k) {
			continue
		}
		n, ok := body.get(k).(json.Number)
		v, err := n.Int64()
		if !ok || err != nil || v < 1 {
			return nil, errors.New("invalid output limit")
		}
		c.limit = min(c.limit, int(v))
		c.explicit = true
		break
	}
	messages, ok := body.get("messages").([]any)
	if !ok {
		return nil, errors.New("missing messages")
	}
	for _, entry := range messages {
		msg, _ := entry.(*object)
		role := msg.str("role")
		switch role {
		case "system", "developer":
			// The private launcher supplies its own short instructions.
			if dedicated {
				continue
			}
		case "tool":
			if dedicated {
				c.results = append(c.results, len(c.turns))
			}
		case "assistant":
			if msg.get("tool_calls") != nil {
				calls, ok := msg.get("tool_calls").([]any)
				if !ok {
					return nil, errors.New("invalid tool history")
				}
				for _, item := range calls {
					call, _ := item.(*object)
					fn := call.obj("function")
					if fn == nil {
						return nil, errors.New("invalid call")
					}
					normalizeCall(fn)
					c.turns = append(c.turns, turn{"assistant call", formatJSON(fn)})
				}
				if len(calls) > 0 {
					continue
				}
			}
		case "user":
		default:
			return nil, errors.New("Text only.")
		}
		text, err := textPart(msg.get("content"))
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(text) == "" {
			return nil, errors.New("empty message")
		}
		c.turns = append(c.turns, turn{role, text})
	}
	if len(c.turns) == 0 || !slices.Contains([]string{"user", "tool"}, c.turns[len(c.turns)-1].role) {
		return nil, errors.New("missing user message")
	}
	return c, nil
}

// Keep instructions and calls intact. Redistribute unused space from short
// tool results, reserving at least three shares for the most recent result.
func (c *completion) prompt(budget int) string {
	turns := c.turns
	var b strings.Builder
	b.WriteString(c.guide)
	if budget >= 0 && len(c.results) > 0 {
		turns = slices.Clone(turns)
		rs := slices.Clone(c.results)
		lens := make([]int, len(turns))
		for _, i := range rs {
			lens[i] = utf8.RuneCountInString(turns[i].text)
		}
		last := len(rs) - 1
		slices.SortStableFunc(rs[:last], func(a, b int) int { return lens[a] - lens[b] })
		for j, i := range rs {
			n := budget
			if j < last {
				n /= last - j + 3
			}
			if lens[i] > n {
				turns[i].text = prefix(turns[i].text, n) + "\n[tool output truncated]"
			}
			budget -= min(lens[i], n)
		}
		b.WriteString("\nUse available excerpts. Mention omissions. Do not repeat the same large read.")
	}
	for _, t := range turns {
		b.WriteString("\n" + t.role + ": ")
		b.WriteString(t.text)
	}
	return b.String()
}

type encoder func(string, int) ([]int, error)

func (c *completion) encode(limits q4.Limits, encode encoder) error {
	prompt := c.prompt(-1)
	target := c.limit
	needed := 1
	if len(c.results) > 0 || c.explicit {
		needed = target
	}
	try := func(s string) (bool, error) {
		ids, err := encode(s, 1)
		if errors.Is(err, q4.ErrBounds) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		available := limits.Context + 1 - len(ids)
		if available < needed {
			return false, nil
		}
		c.ids, c.limit = ids, min(target, available)
		return true, nil
	}
	if ok, err := try(prompt); err != nil || ok {
		if ok {
			// Idle replay is only useful with the complete, stable history.
			c.input = prompt
		}
		return err
	}
	if len(c.results) == 0 {
		return q4.ErrBounds
	}
	lo, hi := 0, min(utf8.RuneCountInString(prompt), limits.Context*6)
	for i := 0; i < 10 && lo <= hi; i++ {
		n := (lo + hi) / 2
		if i == 0 {
			n = 0
		}
		ok, err := try(c.prompt(n))
		if err != nil {
			return err
		}
		if ok {
			lo = n + 1
		} else {
			hi = n - 1
		}
	}
	if len(c.ids) == 0 {
		return q4.ErrBounds
	}
	return nil
}
