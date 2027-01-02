package nucq4

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const Cache = "/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd"
const Build = "build/nuc/qwen-moe"

var Shards = [...]struct {
	Size int64
	SHA  string
}{
	{10948032, "3541f3a49fa532033534566924d059f408365636fb0bb7e43743e3a1868e972c"},
	{27989660224, "5adee87dac6970b651dae0221d822f8ffbe99f3dbd49b9f654c750ae091a0634"},
	{4897230240, "70d8ede707bb6c36bdd91c3d728b76378e61a991177cdcc7b65bee70dde5f5e7"},
}

func ShardName(i int) string { return fmt.Sprintf("Qwen4-35B-A3B-Q4_K_M-%05d-of-00003.gguf", i+1) }

type Vocab struct {
	Helper, Metadata string
	Pieces           []string
}

func OpenVocab(root string, loadPieces bool) (*Vocab, error) {
	dir := Cache
	if _, err := os.Stat("/Volumes/Cache"); os.IsNotExist(err) {
		dir = filepath.Join(root, Build, "vocabulary")
	}
	v := &Vocab{Helper: filepath.Join(root, Build, "reference"), Metadata: filepath.Join(dir, ShardName(0))}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, errors.New("語彙ファイルがありません。nuc/QWEN4.md を確認してください")
	}
	if info, err := os.Lstat(v.Metadata); err != nil || !info.Mode().IsRegular() || info.Size() != Shards[0].Size {
		return nil, errors.New("missing or wrong vocabulary file")
	}
	f, err := os.Open(v.Metadata)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != Shards[0].SHA {
		return nil, errors.New("wrong vocabulary digest")
	}
	if loadPieces {
		eog, err := v.ids(context.Background(), "eog", "")
		if err != nil {
			return nil, err
		}
		seen := make(map[int]bool)
		for _, id := range eog {
			if !IsEOG(id) {
				return nil, errors.New("unexpected stop ID")
			}
			seen[id] = true
		}
		if len(seen) != 5 {
			return nil, errors.New("missing stop ID")
		}
		data, err := v.run(context.Background(), "pieces", "")
		if err != nil {
			return nil, err
		}
		v.Pieces, err = ReadPieces(data, VocabSize)
		if err != nil {
			return nil, err
		}
	}
	return v, nil
}

func ReadPieces(data []byte, count int) ([]string, error) {
	pieces := make([]string, count)
	for i := range pieces {
		if len(data) < 4 {
			return nil, io.ErrUnexpectedEOF
		}
		size := int(binary.LittleEndian.Uint32(data))
		if size > 8192 || size > len(data)-4 {
			return nil, errors.New("bad token piece")
		}
		pieces[i] = string(data[4 : 4+size])
		data = data[4+size:]
	}
	if len(data) != 0 {
		return nil, errors.New("extra token pieces")
	}
	return pieces, nil
}

func (v *Vocab) run(parent context.Context, mode, text string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, v.Helper, v.Metadata, mode)
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var failure *exec.ExitError
		if errors.As(err, &failure) {
			last := bytes.TrimSpace(failure.Stderr)
			if bytes.HasSuffix(last, []byte("reference: prompt length")) || bytes.HasSuffix(last, []byte("reference: prompt bytes")) {
				return nil, ErrBounds
			}
		}
		return nil, fmt.Errorf("語彙処理 %s: %w", mode, err)
	}
	return out, nil
}
func (v *Vocab) ids(ctx context.Context, mode, text string) ([]int, error) {
	data, err := v.run(ctx, mode, text)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(string(data))
	ids := make([]int, len(fields))
	for i, f := range fields {
		id, e := strconv.Atoi(f)
		if e != nil || id < 0 || id >= VocabSize {
			return nil, errors.New("bad vocabulary ID")
		}
		ids[i] = id
	}
	return ids, nil
}
func (v *Vocab) Encode(prompt string, limit int) ([]int, error) {
	return v.EncodeContext(context.Background(), prompt, limit)
}

// EncodeContext allows an incoming turn to preempt idle tokenization.
func (v *Vocab) EncodeContext(ctx context.Context, prompt string, limit int) ([]int, error) {
	if strings.TrimSpace(prompt) == "" || len(prompt) >= 262144 || !utf8.ValidString(prompt) {
		return nil, ErrBounds
	}
	ids, err := v.ids(ctx, "encode", prompt)
	if err != nil {
		return nil, err
	}
	return ids, ValidateQuestion(ids, limit)
}
func (v *Vocab) Suffix() ([]int, error) {
	return v.ids(context.Background(), "raw", "<|im_end|>\n<|im_start|>assistant\n<think></think>")
}

// Display preserves printable text while escaping terminal and bidi controls.
func Display(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c == '\t' || c == '\n' || unicode.IsPrint(c) {
			b.WriteRune(c)
			continue
		}
		if c == '\r' {
			b.WriteString("\\r")
		} else if c < 256 {
			fmt.Fprintf(&b, "\\x%02x", c)
		} else if c < 65536 {
			fmt.Fprintf(&b, "\\u%04x", c)
		} else {
			fmt.Fprintf(&b, "\\U%08x", c)
		}
	}
	return b.String()
}

// Token boundaries may split a UTF-8 character.
type Renderer struct {
	pending string
	Emit    func(string)
}

func (r *Renderer) Push(piece string) {
	s := r.pending + piece
	var b strings.Builder
	for len(s) > 0 && utf8.FullRuneInString(s) {
		c, n := utf8.DecodeRuneInString(s)
		b.WriteRune(c)
		s = s[n:]
	}
	r.pending = s
	if b.Len() > 0 {
		r.Emit(Display(b.String()))
	}
}
func (r *Renderer) Finish() {
	if r.pending != "" {
		r.Emit("\uFFFD")
		r.pending = ""
	}
}
