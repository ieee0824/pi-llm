package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ieee0824/pi-llm/internal/nucq4/dot"
)

// dot restore validates the idle guest, mode, Q8, batch width, prefix,
// vector state and model. A chat can evict the shared public tool list.
// Only re-prime it if absent, outside the timed launches.
func checkGuest(ctx context.Context) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	return dot.Run(ctx, root, []string{"restore"}, io.Discard)
}

func collect(ctx context.Context, runs []trial, path string) error {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(base, "tty-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	project := filepath.Join(scratch, "project")
	if err = os.Mkdir(project, 0700); err != nil {
		return err
	}
	staged := make(map[string]bool)
	for _, t := range runs {
		if staged[t.install()] {
			continue
		}
		if err = stage(filepath.Join(scratch, t.install()), t); err != nil {
			return fmt.Errorf("stage %s: %w", t.Version, err)
		}
		staged[t.install()] = true
	}
	var last result
	for i, t := range runs {
		if err = checkGuest(ctx); err != nil {
			return err
		}
		fmt.Printf("%s %02d/%02d %s %s %s\n", time.Now().Format("15:04:05"), i+1, len(runs), t.Mode, t.Task, t.Version)
		r, err := session(ctx, filepath.Join(scratch, t.install()), project, t)
		if e := json.NewEncoder(out).Encode(r); e != nil {
			return e
		}
		if e := out.Sync(); e != nil {
			return e
		}
		if err != nil {
			return err
		}
		if err = r.check(); err != nil {
			return err
		}
		fmt.Printf("ready %.3fs", r.Ready)
		for k, s := range r.Turns {
			fmt.Printf(" | %d-%d in %d out %.3fs %.2f tok/s draft %d/%d", s.Inputs, s.Skipped, s.Outputs-1, s.Display, s.speed(), *s.Accepted, *s.Proposed)
			if t.Order == 2 {
				if e := compare(last.Turns[k], s); e != nil {
					return fmt.Errorf("turn %d: %w", k+1, e)
				}
			}
		}
		fmt.Println()
		last = r
	}
	if err = checkGuest(ctx); err != nil {
		return err
	}
	fmt.Println("guest state OK")
	return nil
}

func live(runs []trial, path string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return collect(ctx, runs, path)
}
