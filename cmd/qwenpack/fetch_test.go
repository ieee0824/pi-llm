package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testResponse func(*http.Request) (*http.Response, error)

func (f testResponse) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVerifiedFetch(t *testing.T) {
	dir := t.TempDir()
	a := artifact{"sample", 3, fmt.Sprintf("%x", sha256.Sum256([]byte("abc")))}
	p := filepath.Join(dir, a.name)
	body := ""
	calls := 0
	client := &http.Client{Transport: testResponse(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != snapshot+a.name {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	for _, body = range []string{"ab", "abd", "abcd"} {
		if a.ensure(client, snapshot, dir) == nil {
			t.Fatal("bad file published")
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal(entries, err)
		}
	}
	body = "abc"
	for i := 0; i < 2; i++ {
		if err := a.ensure(client, snapshot, dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(p, []byte("own"), 0600); err != nil {
		t.Fatal(err)
	}
	if a.ensure(client, snapshot, dir) == nil {
		t.Fatal("invalid local copy accepted")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "own" || calls != 4 {
		t.Fatal(string(b), err, calls)
	}
}
