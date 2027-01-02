package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func config(port int, key string, agent bool, limits q4.Limits) data {
	model := "nuc/" + Model
	permission := data{"*": "deny"}
	prompt := guide
	if agent {
		for _, name := range []string{"read", "edit", "bash", "grep", "glob"} {
			permission[name] = "ask"
		}
		prompt = "Use tools when necessary."
	}
	timeout := 600000
	if limits.Context > 4096 {
		timeout = 7200000
	}
	return data{
		"provider": data{"nuc": data{
			"npm": "@ai-sdk/openai-compatible", "name": "Intel NUC",
			"options": data{"baseURL": fmt.Sprintf("http://127.0.0.1:%d/v1", port), "apiKey": key, "timeout": timeout},
			"models":  data{Model: data{"name": "Qwen4 35B A3B (NUC)", "tool_call": agent, "limit": data{"context": limits.Context, "output": limits.Output}}},
		}},
		"model": model, "small_model": model, "enabled_providers": []string{"nuc"},
		"agent": data{"nuc": data{"mode": "primary", "prompt": prompt, "permission": permission},
			"title": data{"disable": true}, "summary": data{"disable": true}},
		"default_agent": "nuc", "autoupdate": false, "share": "disabled", "snapshot": false, "compaction": data{"auto": false},
	}
}

func apiKey(home string) (string, error) {
	key := os.Getenv("NUC_API_KEY")
	if key == "" {
		if err := os.MkdirAll(home, 0700); err != nil {
			return "", err
		}
		path := filepath.Join(home, "api-key")
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			_, err = fmt.Fprintln(out, randomID(32))
			if e := out.Close(); err == nil {
				err = e
			}
		}
		if err != nil && !os.IsExist(err) {
			return "", err
		}
		f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return "", err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
			return "", errors.New("API key file must be private")
		}
		raw, err := io.ReadAll(io.LimitReader(f, 4097))
		if err != nil {
			return "", err
		}
		key = strings.TrimSpace(string(raw))
		fmt.Fprintln(os.Stderr, "API key file", path)
	}
	if len(key) == 0 || strings.TrimSpace(key) != key {
		return "", errors.New("invalid API key")
	}
	for _, r := range key {
		if r < 32 || r >= 127 {
			return "", errors.New("invalid API key")
		}
	}
	return key, nil
}

func executable(home string) (string, error) {
	if p, err := exec.LookPath("opencode"); err == nil {
		return filepath.Abs(p)
	}
	local := filepath.Join(home, "node_modules/opencode-darwin-arm64/bin/opencode")
	if p, err := exec.LookPath(local); err == nil {
		return p, nil
	}
	return "", errors.New("OpenCode がありません。nuc/QWEN4.md の導入手順を確認してください。")
}
func arguments(version string, args []string) []string {
	version = strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(version), "opencode "), "v")
	modern := strings.HasPrefix(version, "2.")
	if modern && len(args) == 0 {
		return []string{"--standalone"}
	}
	var out []string
	if len(args) > 0 {
		out = append(out, "run", "--title", "NUC")
	}
	if !modern {
		out = append(out, "--pure")
	}
	out = append(out, "--agent", "nuc", "--model", "nuc/"+Model)
	if len(args) > 0 {
		out = append(out, "--", strings.Join(args, " "))
	}
	return out
}
func environment(home string) []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(name, "OPENCODE_") && name != "NUC_API_KEY" && name != "PWD" {
			env = append(env, entry)
		}
	}
	for _, kind := range []string{"data", "cache", "state", "config"} {
		env = append(env, "XDG_"+strings.ToUpper(kind)+"_HOME="+filepath.Join(home, kind))
	}
	return append(env, "OPENCODE_DISABLE_MODELS_FETCH=1", "OPENCODE_DISABLE_AUTOUPDATE=1", "OPENCODE_DISABLE_PROJECT_CONFIG=1", "OPENCODE_DISABLE_CLAUDE_CODE=1")
}
func client(ctx context.Context, home string, agent bool, args []string) (*exec.Cmd, error) {
	exe, err := executable(home)
	if err != nil {
		return nil, err
	}
	work := filepath.Join(home, "work")
	if agent {
		work, err = os.Getwd()
	} else {
		err = os.MkdirAll(work, 0700)
	}
	if err != nil {
		return nil, err
	}
	env := append(environment(home), "PWD="+work)
	check, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	probe := exec.CommandContext(check, exe, "--version")
	probe.Env = env
	probe.Dir = work
	v, err := probe.Output()
	if err != nil {
		return nil, fmt.Errorf("OpenCode --version: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, arguments(string(v), args)...)
	cmd.Dir, cmd.Env = work, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd, nil
}

// Launch either a private ephemeral OpenCode adapter or the fixed loopback
// API. Shutdown first stops new requests and waits for the active ASK to
// drain. Only then can we clear private checkpoints and DETACH.
func Launch(ctx context.Context, root string, standalone bool, args []string) (err error) {
	if !standalone && len(args) == 1 && args[0] == "--serve" {
		standalone = true
		args = nil
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		if standalone {
			fmt.Println("NUC-OpenAI.command   NUC_API_PORT=24042 / NUC_API_KEY")
		} else {
			fmt.Println("NUC-OpenCode.command [--agent-mode] [質問文]\nNUC_OPENCODE_FAST=0|1  NUC_DRAFT=off|utility|pipeline  NUC_SESSION_CACHE=0|shadow|1|2")
		}
		return nil
	}
	home := filepath.Join(root, "build/nuc/opencode")
	var port int
	var key string
	var cmd *exec.Cmd
	var agent, fast bool
	if standalone {
		if len(args) > 0 {
			return errors.New("NUC-OpenAI.command takes no arguments")
		}
		port = 24042
		if raw, ok := os.LookupEnv("NUC_API_PORT"); ok {
			port, err = strconv.Atoi(raw)
		}
		if err != nil || port < 1 || port > 65535 {
			return errors.New("invalid port")
		}
		key, err = apiKey(home)
	} else {
		fast = true
		if mode, ok := os.LookupEnv("NUC_OPENCODE_FAST"); ok {
			if mode != "1" && mode != "0" {
				return errors.New("NUC_OPENCODE_FAST: 0, 1")
			}
			fast = mode == "1"
		}
		if len(args) > 0 && args[0] == "--agent-mode" {
			agent = true
			args = args[1:]
		}
		cmd, err = client(ctx, home, agent, args)
		key = randomID(32)
	}
	if err != nil {
		return err
	}
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return err
	}
	defer listener.Close()
	port = listener.Addr().(*net.TCPAddr).Port
	v, err := q4.OpenVocab(root, true)
	if err != nil {
		return err
	}
	b := &q4.Board{Persistent: fast}
	defer func() {
		if e := b.Close(); err == nil {
			err = e
		}
	}()
	var t *tracker
	var d *drafts
	var idle *idlePrep
	if !standalone {
		t, err = newTracker(home, fast && (agent || len(args) == 0), fast, v, b)
		if err != nil {
			return err
		}
		if t != nil {
			defer t.discard()
		}
		idle, err = newIdlePrep(len(args) == 0, t, v, b)
		if err != nil {
			return err
		}
		d, err = newDrafts(root, v.Pieces, fast)
		if err != nil {
			return err
		}
	}
	var limits q4.Limits
	err = b.With(ctx, func(q *q4.Channel, g q4.Hello) error {
		if g.Pages != q4.Pages {
			return errors.New("Qwen4 upload incomplete")
		}
		var e error
		limits, e = q.Limits()
		if e != nil {
			return e
		}
		if d != nil {
			if e = d.probe(q); e != nil {
				return e
			}
		}
		if t != nil && t.slots > 0 {
			ok, e := q.ClearSession()
			if e != nil {
				return e
			}
			if !ok {
				t.slots = 0
				idle = nil
			} else if idle != nil {
				indexed, e := q.Indexed()
				if e != nil {
					return e
				}
				if !indexed {
					idle = nil
				}
			}
		}
		return q.Check("VSTATE", g.State)
	})
	if err != nil {
		return err
	}
	h := newHandler(key, limits, v.Encode, func(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
		return b.Generate(ctx, v, req, q4.Options{}, emit)
	})
	h.dedicated, h.fast, h.track, h.idle = !standalone, fast, t, idle
	if d != nil && d.enabled {
		if d.overlap && len(args) == 0 {
			stop := d.preload(ctx)
			defer stop()
		}
		h.draft = d.request
	}
	if cmd != nil {
		content, err := json.Marshal(config(port, key, agent, limits))
		if err != nil {
			return err
		}
		cmd.Env = append(cmd.Env, "OPENCODE_CONFIG_CONTENT="+string(content))
	}
	serverCtx, cancel := context.WithCancel(ctx)
	server := &http.Server{Handler: h, ReadTimeout: 15 * time.Second, ReadHeaderTimeout: 15 * time.Second,
		MaxHeaderBytes: 64 << 10, IdleTimeout: 90 * time.Second, BaseContext: func(net.Listener) context.Context { return serverCtx }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	defer func() {
		cancel()
		if e := server.Shutdown(context.Background()); err == nil {
			err = e
		}
		idle.shutdown()
	}()
	if cmd != nil {
		return cmd.Run()
	}
	fmt.Printf("http://127.0.0.1:%d/v1  %s  Ctrl+C to stop\n", port, Model)
	select {
	case <-ctx.Done():
		return nil
	case e := <-done:
		return e
	}
}
