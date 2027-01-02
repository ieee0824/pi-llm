// nuc-q4 is the Mac client for a directly connected Qwen4 NUC.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"github.com/ieee0824/pi-llm/internal/nucq4/boot"
	"github.com/ieee0824/pi-llm/internal/nucq4/chat"
	"github.com/ieee0824/pi-llm/internal/nucq4/dot"
)

func main() {
	args := os.Args[1:]
	root := "."
	if len(args) >= 2 && args[0] == "--root" {
		root, args = args[1], args[2:]
	}
	root, err := filepath.Abs(root)
	if err == nil {
		err = run(root, args)
	}
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	if errors.Is(err, context.Canceled) {
		os.Exit(130)
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		fmt.Fprintln(os.Stderr, "NUCの応答がありません。電源、直結LAN、他のクライアントの接続を確認してください。")
	} else {
		fmt.Fprintln(os.Stderr, "NUC:", q4.Display(err.Error()))
	}
	os.Exit(1)
}

func run(root string, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("nuc-q4 [--root REPO] {terminal|opencode|serve|dot|boot} [options]")
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "boot":
		return boot.Run(ctx, root, args[1:], os.Stdout)
	case "dot":
		return dot.Run(ctx, root, args[1:], os.Stdout)
	case "opencode", "serve":
		return chat.Launch(ctx, root, args[0] == "serve", args[1:])
	case "terminal":
		return terminal(ctx, root, args[1:], os.Stdin, os.Stdout, os.Stderr)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func terminal(ctx context.Context, root string, args []string, in io.Reader, out, diag io.Writer) error {
	f := flag.NewFlagSet("NUC-Qwen4.command", flag.ContinueOnError)
	f.SetOutput(diag)
	var o q4.Options
	status := f.Bool("status", false, "CPU・メモリ・前回の計算を確認")
	clearPrefix := f.Bool("clear-prefix", false, "共通部分と固定説明の保存領域を解放")
	draft := f.String("draft", "off", "Macの0.5Bモデルで先読み（off・utility・pipeline）")
	limit := f.Int("limit", 64, "最大予測数（1〜1024）")
	f.IntVar(&o.Threads, "threads", 0, "CPUのスレッド数（1・2・4）")
	f.BoolVar(&o.Baseline, "baseline", false, "従来の1スレッド方式")
	f.BoolVar(&o.NoPrefix, "no-prefix", false, "共通の先頭16トークンも再計算")
	f.StringVar(&o.Q8, "q8", "", "4スレッドの計算方式。例 nt-ar-bc-du16-tvfast（初回は追加RAM約17.71 GiB）")
	f.StringVar(&o.Prefill, "prefill", "", "入力方式 "+strings.Join(q4.Prefills, " "))
	f.StringVar(&o.Spec, "spec", "", "質問ごとの先読み "+strings.Join(q4.SpecModes, " "))
	f.Usage = func() {
		fmt.Fprintln(diag, "NUC-Qwen4.command [options] [--] [質問文]\n無指定で対話を開始します。計算方式の詳細は nuc/QWEN4.md を参照してください。")
		f.PrintDefaults()
	}
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 1 || (*clearPrefix || *status) && (f.NArg() != 0 || f.NFlag() != 1) {
		return errors.New("--status、--clear-prefix は単独で指定してください。質問文は1つの引数にまとめてください")
	}
	var invalid bool
	f.Visit(func(v *flag.Flag) {
		if v.Name == "threads" && o.Threads == 0 || v.Value.String() == "" {
			invalid = true
		}
	})
	if invalid || *limit < 1 || *limit > q4.MaxOutput {
		return errors.New("invalid options")
	}
	if err := o.Validate(); err != nil {
		return err
	}
	if *draft != "off" {
		if *draft != "pipeline" && *draft != "utility" {
			return errors.New("--draft は off、pipeline、utility から選んでください")
		}
		if *limit < 3 || o.Baseline || o.Threads != 0 && o.Threads != 4 || o.Spec != "" || o.Prefill != "" && o.Prefill != "mix4" {
			return errors.New("--draft は上限3以上、4スレッド、mix4 で使用してください。--spec とは併用できません")
		}
	}
	board := &q4.Board{Timeout: 90 * time.Second}
	if *status {
		var report string
		err := board.With(ctx, func(c *q4.Channel, h q4.Hello) error {
			var e error
			report, e = c.Summary(h)
			return e
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(out, report)
		return err
	}
	if *clearPrefix {
		if err := board.Clear(ctx, false); err != nil {
			return err
		}
		fmt.Fprintln(out, "固定のヘッダーと対応するツール説明の保存領域を解放しました。モデルはRAMに残っています。")
		return nil
	}
	vocab, err := q4.OpenVocab(root, true)
	if err != nil {
		return err
	}
	ask := func(prompt string) error {
		ids, err := vocab.Encode(prompt, *limit)
		if err != nil {
			return err
		}
		predictor, finish, err := chat.TerminalDraft(root, vocab, *draft)
		if err != nil {
			return err
		}
		defer finish()
		var writeErr error
		r, err := board.Generate(ctx, vocab, q4.Request{IDs: ids, Limit: *limit, Drafter: predictor}, o, func(s string) {
			if writeErr == nil {
				_, writeErr = io.WriteString(out, s)
			}
		})
		if err != nil {
			return err
		}
		if writeErr != nil {
			return writeErr
		}
		fmt.Fprintln(out)
		speed := "—"
		if r.Speed() > 0 {
			speed = fmt.Sprintf("%.2f", r.Speed())
		}
		skip := ""
		if r.Prefix.Skipped != 0 {
			skip = fmt.Sprintf("　共通 %d 個を再利用", r.Prefix.Skipped)
		}
		if len(r.Draft) == 4 {
			skip += fmt.Sprintf("　0.5B %s 候補%d個中%d個採択", *draft, r.Draft[2], r.Draft[3])
		}
		fmt.Fprintf(diag, "初回 %.2f 秒　継続 %s tok/s　表示 %d 個%s\n", r.Times[0], speed, r.Visible(), skip)
		return nil
	}
	if f.NArg() == 1 {
		return ask(f.Arg(0))
	}
	fmt.Fprintln(diag, "Qwen4-35B-A3B　各行が独立した質問です。/detach で終了します。")
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 262144)
	for {
		fmt.Fprint(diag, "> ")
		ready := make(chan bool, 1)
		go func() { ready <- sc.Scan() }()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ok := <-ready:
			if !ok {
				return sc.Err()
			}
		}
		switch strings.TrimSpace(sc.Text()) {
		case "/quit", "/detach":
			return nil
		case "":
			continue
		}
		if err = ask(sc.Text()); err != nil {
			if !errors.Is(err, q4.ErrBounds) {
				return err
			}
			fmt.Fprintln(diag, "入力と出力が上限に収まるよう、質問を短くしてください。")
		}
	}
}
