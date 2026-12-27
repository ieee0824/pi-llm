package main

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const chatUsage = "usage: pillm dev chat [--kv2048 | --kv-fast | (--qwen | --qwen-tuned) [--cpu] [--trace] [--sample[=SEED] | --repeat-penalty=K [--repeat-ngram=4]]] [--keep-open] [--ram [--delta]] [--reuse] [--length N]"

// Each tuned image keeps its original tokenizer, window and wire protocol.
func devWindow(args []string) ([]string, saraWindow, bool, error) {
	rest, fast, err := takeDevFlag(args, "--kv-fast")
	if err != nil {
		return nil, saraBase, false, err
	}
	rest, long, err := takeDevFlag(rest, "--kv2048")
	if err != nil {
		return nil, saraBase, false, err
	}
	rest, qw, err := takeDevFlag(rest, "--qwen")
	if err != nil {
		return nil, saraBase, false, err
	}
	rest, tuned, err := takeDevFlag(rest, "--qwen-tuned")
	if err != nil {
		return nil, saraBase, false, err
	}
	if qw && tuned {
		return nil, saraBase, false, fmt.Errorf("choose either --qwen or --qwen-tuned")
	}
	if qw || tuned {
		if long || fast {
			return nil, saraBase, false, fmt.Errorf("choose either Qwen or K8V7")
		}
		return rest, qwen4096, tuned, nil
	}
	if long || fast {
		return rest, saraKV2048, fast, err
	}
	return rest, saraBase, false, err
}

// A random session tag keeps one chat's opt-in cache separate from
// other clients of the same serial port. It is not authentication.
func chatSession() string {
	var b [8]byte
	rand.Read(b[:])
	if b == [8]byte{} {
		b[0] = 1
	}
	return fmt.Sprintf("%x", b)
}

type devChatOptions struct {
	window                            saraWindow
	limit                             int
	ram, reuse, delta, keepOpen, fast bool
	penalty                           bool
}

func chatOptions(args []string) (devChatOptions, error) {
	return saraBase.chatOptions(args)
}

func (s saraWindow) chatOptions(args []string) (devChatOptions, error) {
	o := devChatOptions{window: s}
	var length []string
	for len(args) > 0 {
		switch {
		case args[0] == "--keep-open" && !o.keepOpen:
			o.keepOpen = true
		case args[0] == "--ram" && !o.ram:
			o.ram = true
		case args[0] == "--reuse" && !o.reuse:
			o.reuse = true
		case args[0] == "--delta" && !o.delta:
			o.delta = true
		case args[0] == "--length" && len(args) > 1 && length == nil:
			length = args[:2]
			args = args[1:]
		default:
			return devChatOptions{}, fmt.Errorf("%s", chatUsage)
		}
		args = args[1:]
	}
	if o.delta && !o.ram {
		return devChatOptions{}, fmt.Errorf("--delta requires --ram")
	}
	if o.delta && s == qwen4096 {
		return devChatOptions{}, fmt.Errorf("--qwen cannot use Sarashina SD deltas")
	}
	if o.delta && s == saraKV2048 {
		return devChatOptions{}, fmt.Errorf("K8V7 uses the original SD model and cannot be combined with --delta")
	}
	n, err := s.chatLength(length)
	if err != nil {
		return devChatOptions{}, err
	}
	o.limit = n
	return o, nil
}

// Only the RAM chat gets an update callback. Never interpret the prompt
// as a path, arbitrary command, or additional argument to an update.
func (o devChatOptions) updateArgs(action string) []string {
	if action == "status" {
		return []string{"status"}
	}
	args := []string{action, "--if-changed"}
	if o.window == qwen4096 {
		if o.fast {
			return append(args, "--qwen-tuned")
		}
		if o.penalty {
			return append(args, devQwenPenaltyPath, devQwenModelPath)
		}
		return append(args, "--qwen")
	}
	if o.window == saraKV2048 {
		path := devKVKernelPath
		if o.fast {
			path = devKVFastPiKernelPath
		}
		return append(args, "--sd-model", path)
	}
	if o.delta {
		args = append(args, "--delta")
	}
	return args
}

func chatLength(args []string) (int, error) {
	return saraBase.chatLength(args)
}

func (s saraWindow) chatLength(args []string) (int, error) {
	if len(args) == 0 {
		return 24, nil
	}
	if len(args) == 2 && args[0] == "--length" {
		n, e := strconv.Atoi(args[1])
		if e == nil && n >= 1 && n <= s.maxOutput() {
			return n, nil
		}
	}
	return 0, fmt.Errorf("%s\n--length requires 1..%d tokens", chatUsage, s.maxOutput())
}

// Validate the complete command before opening the port (even for --ram).
func devTalk(args []string, in io.Reader, w io.Writer, open devAccess) error {
	params, window, fast, err := devWindow(args[1:])
	if err != nil {
		return err
	}
	params, cpu, trace, err := window.qwenFlags(params)
	if err != nil {
		return err
	}
	params, sample, err := window.sampling(params)
	if err != nil {
		return err
	}
	opts := devChatOptions{window: window}
	var frame string
	if args[0] == "ask" {
		frame, opts.ram, err = window.askOptions(params)
	} else {
		opts, err = window.chatOptions(params)
	}
	if err != nil {
		return err
	}
	// Check/activate tuned images by CRC. A device's window alone does
	// not identify the selected implementation.
	if fast && !opts.ram {
		if window == qwen4096 {
			return fmt.Errorf("調整版の選択には --qwen-tuned --ram を使用してください。起動済みのQwenには --qwen で接続できます")
		}
		return fmt.Errorf("Piで高速化版を指定するには --kv-fast --ram を使用してください。起動済みのK8V7版には --kv2048 で接続できます")
	}
	opts.fast = fast
	opts.penalty = sample.penalty != 0
	var initial func(*device) error
	if opts.ram {
		initial, err = prepareDevUpdate(opts.updateArgs("run"), w)
		if err != nil {
			return err
		}
	}
	// Keep buffered input and /length across connections, but never carry
	// a device reader or a prefix-cache session across a disconnect.
	chat := chatInput{limit: opts.limit, window: window}
	run := func(access devAccess) error {
		var session string
		if opts.reuse {
			session = chatSession()
		}
		ask := func(frame string) error {
			err := access(func(d *device) error { return d.devAskEngine(w, sample.apply(frame, w), session, window, cpu, trace) })
			if opts.keepOpen && chatLinkLost(err) {
				return chatInterrupted{err}
			}
			return err
		}
		var update func(string) error
		if opts.ram {
			update = func(action string) error { return devUpdateCommand(access, opts.updateArgs(action), w) }
			if initial != nil {
				if err := access(initial); err != nil {
					return err
				}
				initial = nil
			} else {
				fmt.Fprintln(w, "RAMは自動更新していません。/status で状態を確認し、必要なら /reload で手元のビルドを反映してください。")
			}
		} else if chat.scanner != nil {
			fmt.Fprintln(w, "Piの電源が切れた場合はSD版に戻ります。RAM版を使うには /quit の後、--ram を付けて起動してください。")
		}
		if args[0] == "ask" {
			return ask(frame)
		}
		return chat.loop(in, w, ask, update)
	}
	// In particular, don't close and re-open immediately between an
	// ask --ram update and its single prompt. DTR changes reset the receiver.
	if opts.keepOpen || (args[0] == "ask" && opts.ram) {
		return open(func(d *device) error { return run(devConnected(d)) })
	}
	return run(open)
}

// A prompt may already have reached the Pi. Only resume reading the next
// line. An interrupted RAM update must still abort the whole session.
type chatInterrupted struct{ error }

func (e chatInterrupted) Unwrap() error { return e.error }

func chatLinkLost(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.ENODEV) ||
		errors.Is(err, syscall.EIO) || errors.Is(err, syscall.EPIPE)
}

func reconnectChat(open devAccess, w io.Writer) devAccess {
	return func(run func(*device) error) error {
		var deadline time.Time
		for {
			opened := false
			err := open(func(d *device) error {
				opened = true
				if !deadline.IsZero() {
					fmt.Fprintln(w, "Pi-LLMのUSBポートを開きました。")
				}
				return run(d)
			})
			if opened {
				var interrupted chatInterrupted
				if !errors.As(err, &interrupted) {
					return err
				}
				fmt.Fprintln(w, "\nUSB接続が切れました。直前の質問は再送しません。必要なら接続後に再入力してください。")
				deadline = time.Time{}
			} else if !errors.Is(err, errPiAbsent) && !errors.Is(err, syscall.ENOENT) && !chatLinkLost(err) {
				return err
			}
			if deadline.IsZero() {
				fmt.Fprintln(w, "Pi-LLMのUSB接続を最大30秒待ちます。Ctrl+C で終了できます。")
				deadline = time.Now().Add(30 * time.Second)
			}
			left := time.Until(deadline)
			if left <= 0 {
				return fmt.Errorf("%w。USBの接続待ちがタイムアウトしました。Piの電源を切り、別のUSBポートで再接続してください", err)
			}
			time.Sleep(min(time.Second, left))
		}
	}
}

// The Pi receives independent prompts, even when sharing a serial link.
func devChat(r io.Reader, w io.Writer, limit int, ask func(string) error) error {
	return devChatLoop(r, w, limit, ask, nil)
}

func devChatLoop(r io.Reader, w io.Writer, limit int, ask func(string) error, update func(string) error) error {
	chat := chatInput{limit: limit}
	return chat.loop(r, w, ask, update)
}

type chatInput struct {
	scanner *bufio.Scanner
	limit   int
	window  saraWindow
}

func (c *chatInput) loop(r io.Reader, w io.Writer, ask func(string) error, update func(string) error) error {
	if c.scanner == nil {
		c.scanner = bufio.NewScanner(r)
		c.scanner.Buffer(make([]byte, 4096), 1<<20)
		fmt.Fprintln(w, "1行ずつ入力して Enter を押してください。毎回独立した質問として送ります。")
		if c.window == qwen4096 {
			fmt.Fprintln(w, "Qwen2.5-Coder 0.5B、4bit。会話テンプレートを含む入力と生成の合計は4,096トークンまでです。")
		}
		if c.window == saraKV2048 {
			fmt.Fprintln(w, "K8V7版を使用します。制御用3トークンを含む入力と生成上限の合計は2,048トークンまでです。")
		}
		fmt.Fprintf(w, "生成は最大%dトークン。/length 48 で長さを変更、/quit で終了できます。\n", c.limit)
		if update != nil {
			fmt.Fprintln(w, "/status で状態を確認、/plan で変更を見積もり、/reload で手元のビルドをRAMに反映できます。")
		}
	}
	in := c.scanner
	for {
		fmt.Fprint(w, "あなた > ")
		if !in.Scan() {
			fmt.Fprintln(w)
			return in.Err()
		}
		prompt := in.Text()
		parts := strings.Fields(prompt)
		if len(parts) == 0 {
			continue
		}
		if len(parts) == 1 && (parts[0] == "/exit" || parts[0] == "/quit") {
			return nil
		}
		if parts[0] == "/status" || parts[0] == "/plan" || parts[0] == "/reload" {
			if update == nil {
				fmt.Fprintln(w, "この操作は dev chat --ram または dev sim で使えます。")
				continue
			}
			if len(parts) != 1 {
				fmt.Fprintln(w, "操作名だけを1行で入力してください。")
				continue
			}
			action := strings.TrimPrefix(parts[0], "/")
			if action == "reload" {
				action = "run"
			}
			if err := update(action); err != nil {
				var build devBuildError
				if errors.As(err, &build) {
					fmt.Fprintf(w, "手元のビルドを確認できません。RAMは変更していません。%v\n", build)
					continue
				}
				return err
			}
			continue
		}
		if parts[0] == "/length" {
			n, err := c.window.chatLength(append([]string{"--length"}, parts[1:]...))
			if err != nil {
				fmt.Fprintf(w, "/length の後に1〜%dの整数を指定してください。\n", c.window.maxOutput())
				continue
			}
			c.limit = n
			fmt.Fprintf(w, "最大%dトークンに変更しました。\n", c.limit)
			continue
		}
		frame, err := c.window.frame(prompt, c.limit)
		if err != nil {
			if c.window == qwen4096 {
				fmt.Fprintln(w, err)
				continue
			}
			fmt.Fprintf(w, "入力は%d,%03dバイト以内のUTF-8で、記号「▁」を含めずに書いてください。\n", c.window.inputBytes()/1000, c.window.inputBytes()%1000)
			continue
		}
		if err = ask(frame); err != nil {
			if update != nil && errors.Is(err, errQwenNotRunning) {
				fmt.Fprintln(w, "Qwenが起動していません。/reload でRAMに転送できます。")
				continue
			}
			if update != nil && errors.Is(err, errKVNotRunning) {
				fmt.Fprintf(w, "%v。質問は送信していません。/reload でRAM版に切り替えた後、再入力してください。\n", errKVNotRunning)
				continue
			}
			if errors.Is(err, errSaraContext) {
				fmt.Fprintf(w, "入力と生成上限の合計は%d,%03dトークンまでです。質問を短くするか、/length で上限を下げてください。\n", c.window.tokens()/1000, c.window.tokens()%1000)
				continue
			}
			return err
		}
	}
}
