package main

import (
	"bufio"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The guest owns inference. Keep the same JSON shape as qwenpack -variant ref.
type nucPrediction struct {
	ID, Runner    int
	Logit, Second float32
}

type nucAnswer struct {
	Prompt   string
	InputIDs []int
	Tokens   []nucPrediction
	Text     string
	EOS      bool
	Reused   int `json:",omitempty"`
}

type nucLink struct {
	in         *bufio.Reader
	out        io.Writer
	trace      io.Writer
	progress   io.Writer
	timing     io.Writer
	session    string
	previous   []int
	fourSerial int
}

var errNucQuestion = errors.New("質問を処理できません")

func (l *nucLink) send(line string) error {
	n, err := io.WriteString(l.out, line)
	if err == nil && n != len(line) {
		return io.ErrShortWrite
	}
	return err
}

func (l *nucLink) read() (string, error) {
	s, err := readRecord(l.in, 32<<10)
	if err != nil {
		return "", fmt.Errorf("NUC read: %w", err)
	}
	if l.trace != nil {
		fmt.Fprintln(l.trace, saraTerminal(s))
	}
	return s, nil
}

func (l *nucLink) expect(want string) error {
	s, err := l.read()
	if err != nil {
		return err
	}
	if s != want {
		return fmt.Errorf("NUC expected %q, received %.160q", want, s)
	}
	return nil
}

func (l *nucLink) exchange(request, reply string) error {
	if err := l.send(request + "\n"); err != nil {
		return err
	}
	return l.expect(reply)
}

func nucID(s string) (int, error) {
	id, err := strconv.Atoi(s)
	if err != nil || id < 0 || id >= qwen4096.vocab() || strconv.Itoa(id) != s {
		return 0, fmt.Errorf("bad Qwen token ID %.16q", s)
	}
	return id, nil
}

func nucScore(s string) (float32, error) {
	b, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 8 || b&0x7f800000 == 0x7f800000 {
		return 0, fmt.Errorf("bad Qwen score %.16q", s)
	}
	return math.Float32frombits(uint32(b)), nil
}

func nucToken(s string) (nucPrediction, []byte, error) {
	f := strings.Split(s, " ")
	var p nucPrediction
	if len(f) != 6 || f[0] != "TOKEN" {
		return p, nil, fmt.Errorf("expected TOKEN, received %.100q", s)
	}
	id, e1 := nucID(f[1])
	runner, e2 := nucID(f[2])
	top, e3 := nucScore(f[3])
	second, e4 := nucScore(f[4])
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || id == runner || top < second {
		return p, nil, fmt.Errorf("malformed NUC prediction")
	}
	p = nucPrediction{id, runner, top, second}
	if qwen4096.eos(id) && f[5] == "-" {
		return p, nil, nil
	}
	b, err := hex.DecodeString(f[5])
	if err != nil || len(b) == 0 || len(b) > qwen4096.pieceLimit() || qwen4096.eos(id) {
		return p, nil, fmt.Errorf("invalid piece for token %d", id)
	}
	return p, b, nil
}

// Only count visible tokens after the first prediction. Keep the time spent
// producing EOS in the interval, matching the NUC single-stream measurements.
func (a nucAnswer) continuation(span float64) (int, string) {
	n := len(a.Tokens) - 1
	if a.EOS {
		n--
	}
	if n <= 0 || span <= 0 {
		return max(n, 0), "NA"
	}
	return n, fmt.Sprintf("%.2f", float64(n)/span)
}

// Enforce the ordering as well as the bounds. Each batch has four progress
// reports. A missing batch, duplicated token or premature DONE is an error.
func (l *nucLink) ask(prompt string, limit int, stream io.Writer) (nucAnswer, error) {
	a := nucAnswer{Prompt: prompt}
	frame, err := qwenFrame(prompt, limit)
	if err != nil {
		return a, fmt.Errorf("%w (%v)", errNucQuestion, err)
	}
	if l.session != "" {
		frame = ":@" + l.session + frame[1:]
	}
	sent := time.Now()
	if err := l.send(frame); err != nil {
		return a, err
	}
	previous := l.previous
	l.previous = nil
	s, err := l.read()
	if err != nil {
		return a, err
	}
	started := time.Now()
	var first, last time.Time
	switch s {
	case "ERROR model":
		return a, fmt.Errorf("%w。/load PATH でモデルを転送してください", errNucQuestion)
	case "ERROR pool unavailable":
		return a, fmt.Errorf("%w (%s)。/poolcheck で確認するか /kernel pi-block-guide-avx2-mp に戻してください", errNucQuestion, s)
	case "ERROR mp", "ERROR memory":
		return a, fmt.Errorf("%w (%s)。/kernel tile で切り替えられます", errNucQuestion, s)
	case "ERROR context":
		return a, fmt.Errorf("%w。入力と生成上限の合計が4,096トークンを超えました", errNucQuestion)
	case "ERROR frame", "ERROR limit", "ERROR input", "ERROR utf8":
		return a, fmt.Errorf("%w (%s)", errNucQuestion, s)
	}
	f := strings.Split(s, " ")
	if f[0] != "INPUT" || len(f)-1+limit > qwen4096.tokens() {
		return a, fmt.Errorf("NUC expected INPUT, received %.100q", s)
	}
	for _, part := range f[1:] {
		id, err := nucID(part)
		if err != nil {
			return a, err
		}
		a.InputIDs = append(a.InputIDs, id)
	}
	if !qwen4096.validInput(a.InputIDs) {
		return a, fmt.Errorf("bad Qwen chat template")
	}
	if l.progress != nil {
		fmt.Fprintf(l.progress, "入力はテンプレート込みで%dトークンです。\n", len(a.InputIDs))
	}
	var pieces saraPieces
	past := 0
	if l.session != "" {
		msg, err := l.read()
		if err != nil {
			return a, err
		}
		field, ok := strings.CutPrefix(msg, "PREFIX ")
		n, err := strconv.Atoi(field)
		if !ok || err != nil || strconv.Itoa(n) != field || n < 0 || n == 1 || n >= len(a.InputIDs) || n > len(previous) || !slices.Equal(previous[:n], a.InputIDs[:n]) {
			return a, fmt.Errorf("invalid NUC reused prefix %.100q", msg)
		}
		past, a.Reused = n, n
		if l.progress != nil && n != 0 {
			fmt.Fprintf(l.progress, "冒頭の%dトークンを再利用します。\n", n)
		}
	}
	end := "limit"
	for i := 0; i < limit; i++ {
		for past < len(a.InputIDs)+i {
			past = min(past+16, len(a.InputIDs)+i)
			for layer := 6; layer <= 24; layer += 6 {
				if err := l.expect(fmt.Sprintf("PROGRESS %d %d", past, layer)); err != nil {
					return a, err
				}
			}
			if i == 0 && l.progress != nil {
				fmt.Fprintf(l.progress, "入力処理 %d / %d\n", past, len(a.InputIDs))
			}
		}
		s, err := l.read()
		if err != nil {
			return a, err
		}
		p, b, err := nucToken(s)
		if err != nil {
			return a, err
		}
		if l.timing != nil {
			last = time.Now()
			if i == 0 {
				first = last
			}
		}
		a.Tokens = append(a.Tokens, p)
		if qwen4096.eos(p.ID) {
			a.EOS, end = true, "eos"
			break
		}
		pieces.buf = append(pieces.buf, b...)
		if err := pieces.emit(stream, false); err != nil {
			return a, err
		}
	}
	if err := l.expect("DONE " + end); err != nil {
		return a, err
	}
	if l.timing != nil {
		total := time.Since(sent)
		span := last.Sub(first).Seconds()
		rate := "NA"
		if span > 0 && len(a.Tokens) > 1 {
			rate = fmt.Sprintf("%.4f", float64(len(a.Tokens)-1)/span)
		}
		fmt.Fprintf(l.timing, "NUC timing inputs=%d reused=%d predictions=%d first_s=%.6f decode_s=%.6f predictions_per_s=%s\n",
			len(a.InputIDs), a.Reused, len(a.Tokens), first.Sub(started).Seconds(), span, rate)
		// Include tokenization and worker startup, outside the legacy timer.
		fmt.Fprintf(l.timing, "NUC request first_s=%.6f total_s=%.6f\n", first.Sub(sent).Seconds(), total.Seconds())
		if l.progress != nil {
			n, visible := a.continuation(span)
			if visible == "NA" {
				fmt.Fprintf(l.progress, "継続出力 %dトークン、速度は計算できません。\n", n)
			} else {
				fmt.Fprintf(l.progress, "継続出力 %dトークン、%sトークン/秒（先頭と終了記号を除く）\n", n, visible)
			}
		}
	}
	if l.session != "" {
		l.previous = slices.Clone(a.InputIDs)
	}
	a.Text = strings.ToValidUTF8(string(pieces.buf), "�")
	return a, pieces.emit(stream, true)
}

// Inventory-only boot. Require an explicit terminator and the three basic
// records. Optional firmware protocols can legitimately be unavailable.
func (l *nucLink) inventory(w io.Writer) error {
	if err := l.send("INFO\n"); err != nil {
		return err
	}
	basic := []string{"CPU", "MEMORY", "PROTO"}
	for i := 0; i < 256; i++ {
		s, err := l.read()
		if err != nil {
			return err
		}
		if s == "DONE info" && i >= len(basic) {
			return nil
		}
		line, ok := strings.CutPrefix(s, "INFO ")
		if !ok || len(line) == 0 || len(line) > 256 || i < len(basic) && !strings.HasPrefix(line, basic[i]+" ") {
			return fmt.Errorf("invalid inventory record %.100q", s)
		}
		if _, err := fmt.Fprintln(w, saraTerminal(line)); err != nil {
			return err
		}
	}
	return fmt.Errorf("inventory exceeded 256 records")
}
