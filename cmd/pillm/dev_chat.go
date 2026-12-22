package main

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const chatUsage = "usage: pillm dev chat [--keep-open] [--ram [--delta]] [--reuse] [--length 1..1020]"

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
	limit                       int
	ram, reuse, delta, keepOpen bool
}

func chatOptions(args []string) (devChatOptions, error) {
	var o devChatOptions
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
	n, err := chatLength(length)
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
	if o.delta {
		args = append(args, "--delta")
	}
	return args
}

func chatLength(args []string) (int, error) {
	if len(args) == 0 {
		return 24, nil
	}
	if len(args) == 2 && args[0] == "--length" {
		n, e := strconv.Atoi(args[1])
		if e == nil && n >= 1 && n <= 1020 {
			return n, nil
		}
	}
	return 0, fmt.Errorf("%s", chatUsage)
}

// Validate the complete command before opening the port (even for --ram).
func devTalk(args []string, in io.Reader, w io.Writer, open devAccess) error {
	var opts devChatOptions
	var frame string
	var err error
	if args[0] == "ask" {
		frame, opts.ram, err = devAskOptions(args[1:])
	} else {
		opts, err = chatOptions(args[1:])
	}
	if err != nil {
		return err
	}
	var initial func(*device) error
	if opts.ram {
		initial, err = prepareDevUpdate(opts.updateArgs("run"), w)
		if err != nil {
			return err
		}
	}
	run := func(access devAccess) error {
		var session string
		if opts.reuse {
			session = chatSession()
		}
		ask := func(frame string) error {
			return access(func(d *device) error { return d.devAskSession(w, frame, session) })
		}
		var update func(string) error
		if opts.ram {
			update = func(action string) error { return devUpdateCommand(access, opts.updateArgs(action), w) }
			if err := access(initial); err != nil {
				return err
			}
		}
		if args[0] == "ask" {
			return ask(frame)
		}
		return devChatLoop(in, w, opts.limit, ask, update)
	}
	// In particular, don't close and re-open immediately between an
	// ask --ram update and its single prompt. DTR changes reset the receiver.
	if opts.keepOpen || (args[0] == "ask" && opts.ram) {
		return open(func(d *device) error { return run(devConnected(d)) })
	}
	return run(open)
}

// The Pi receives independent prompts, even when sharing a serial link.
func devChat(r io.Reader, w io.Writer, limit int, ask func(string) error) error {
	return devChatLoop(r, w, limit, ask, nil)
}

func devChatLoop(r io.Reader, w io.Writer, limit int, ask func(string) error, update func(string) error) error {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 4096), 1<<20)
	fmt.Fprintln(w, "1行ずつ入力して Enter を押してください。毎回独立した質問として送ります。")
	fmt.Fprintf(w, "生成は最大%dトークン。/length 48 で長さを変更、/quit で終了できます。\n", limit)
	if update != nil {
		fmt.Fprintln(w, "/status で状態を確認、/plan で変更を見積もり、/reload で手元のビルドをRAMに反映できます。")
	}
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
			n, err := chatLength(append([]string{"--length"}, parts[1:]...))
			if err != nil {
				fmt.Fprintln(w, "/length の後に1〜1020の整数を指定してください。")
				continue
			}
			limit = n
			fmt.Fprintf(w, "最大%dトークンに変更しました。\n", limit)
			continue
		}
		frame, err := saraFrame(prompt, limit)
		if err != nil {
			fmt.Fprintln(w, "入力は4,096バイト以内のUTF-8で、記号「▁」を含めずに書いてください。")
			continue
		}
		if err = ask(frame); err != nil {
			if errors.Is(err, errSaraContext) {
				fmt.Fprintln(w, "入力と生成上限の合計は1,024トークンまでです。質問を短くするか、/length で上限を下げてください。")
				continue
			}
			return err
		}
	}
}
