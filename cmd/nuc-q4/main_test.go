package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"strings"
	"testing"
)

func TestClientHelp(t *testing.T) {
	// Help and conflicting options must stop before opening a model or socket.
	var diag bytes.Buffer
	err := terminal(context.Background(), t.TempDir(), []string{"--help"}, strings.NewReader(""), io.Discard, &diag)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
	for _, name := range []string{"status", "threads", "clear-prefix", "limit", "baseline", "prefill", "draft", "spec", "q8", "no-prefix"} {
		if !strings.Contains(diag.String(), "-"+name) {
			t.Errorf("missing --%s", name)
		}
	}
}
func TestClientRejectsConflictingOptions(t *testing.T) {
	for _, args := range []string{
		"--status --clear-prefix", "--status hello", "--clear-prefix --threads 1", "--threads 3", "--threads 0", "--threads 2 --baseline", "--limit 1025",
		"--draft auto", "--draft pipeline --spec off", "--draft pipeline --threads 2", "--draft utility --prefill pair4", "--draft utility --limit 2", "--baseline --draft pipeline",
		"--prefill unknown", "--spec pair --threads 1", "--q8 fake", "--q8=", "two words",
	} {
		err := terminal(context.Background(), t.TempDir(), strings.Fields(args), strings.NewReader(""), io.Discard, io.Discard)
		if err == nil || strings.Contains(err.Error(), "語彙") {
			t.Errorf("did not reject %s before touching the model: %v", args, err)
		}
	}
}
func TestInvalidSubcommands(t *testing.T) {
	for _, args := range []string{"unrecognized", "boot transfer", "boot switch a", "boot vm", "boot vm e f g --only other", "boot check", "boot fetch --verify", "dot micro", "dot report --from-runs only", "dot merge name extra", "dot unknown", "serve bad"} {
		if err := run(t.TempDir(), strings.Fields(args)); err == nil {
			t.Errorf("unexpected success %q", args)
		}
	}
}
