package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A complete response may have up to 2044 pieces of 24 bytes, each
// escaped as four characters. Other records are considerably smaller.
const saraLineLimit = 2048*24*4 + 128

func saraReadLine(r *bufio.Reader) (string, error) { return readRecord(r, saraLineLimit) }
func readRecord(r *bufio.Reader, limit int) (string, error) {
	var b strings.Builder
	for {
		part, err := r.ReadSlice('\n')
		if b.Len()+len(part) > limit {
			return "", fmt.Errorf("overlong Sarashina record")
		}
		b.Write(part)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return "", err
		}
		return strings.TrimSuffix(strings.TrimSuffix(b.String(), "\n"), "\r"), nil
	}
}

// Do not let generated terminal commands or bidi controls reach a shell.
// Preserve whitespace useful in prose. Logs compare the original bytes.
func saraTerminal(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) || r == '\u3000' {
			b.WriteRune(r)
			continue
		}
		if r <= 0xff {
			fmt.Fprintf(&b, "\\x%02x", r)
		} else if r <= 0xffff {
			fmt.Fprintf(&b, "\\u%04x", r)
		} else {
			fmt.Fprintf(&b, "\\U%08x", r)
		}
	}
	return b.String()
}

type saraPieces struct {
	window  saraWindow
	count   int
	buf     []byte
	emitted int
	invalid bool
}

func (p *saraPieces) emit(w io.Writer, final bool) error {
	var s strings.Builder
	for p.emitted < len(p.buf) {
		rest := p.buf[p.emitted:]
		if !final && !utf8.FullRune(rest) {
			break
		}
		r, n := utf8.DecodeRune(rest)
		p.emitted += n
		bad := r == utf8.RuneError && n == 1
		// Match strings.ToValidUTF8 for runs of invalid byte-fallback
		// tokens, including a truncated code point at the output limit.
		if !bad || !p.invalid {
			s.WriteRune(r)
		}
		p.invalid = bad
	}
	if s.Len() == 0 {
		return nil
	}
	_, err := io.WriteString(w, saraTerminal(s.String()))
	return err
}

func (p *saraPieces) accept(w io.Writer, fields []string, ids []int) error {
	if len(fields) != 4 || len(ids) != p.count+1 || fields[1] != strconv.Itoa(len(ids)) || fields[2] != strconv.Itoa(ids[p.count]) {
		return fmt.Errorf("piece/token mismatch")
	}
	id, encoded := ids[p.count], fields[3]
	if p.window.eos(id) {
		if encoded != "-" {
			return fmt.Errorf("nonempty EOS piece")
		}
	} else {
		if len(encoded) == 0 || len(encoded) > 2*p.window.pieceLimit() {
			return fmt.Errorf("bad piece size")
		}
		raw, err := hex.DecodeString(encoded)
		if err != nil || (p.window != qwen4096 && id >= 15 && id < 271 && (len(raw) != 1 || int(raw[0]) != id-15)) {
			return fmt.Errorf("bad tokenizer piece for ID %d", id)
		}
		p.buf = append(p.buf, raw...)
	}
	p.count++
	return p.emit(w, false)
}

func (p *saraPieces) verify(w io.Writer, n int, text string) error {
	if n != p.count || string(p.buf) != text {
		return fmt.Errorf("stream disagrees with final TEXT")
	}
	return p.emit(w, true)
}
