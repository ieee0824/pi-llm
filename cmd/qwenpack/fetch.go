package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const snapshot = "https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct/resolve/ea3f2471cf1b1f0db85067f1ef93848e38e88c25/"

type artifact struct {
	name string
	size int64
	sha  string
}

// Only immutable data files from the pinned model. No upstream scripts.
var sources = []artifact{
	{"LICENSE", 11343, "832dd9e00a68dd83b3c3fb9f5588dad7dcf337a0db50f7d9483f310cd292e92e"},
	{"config.json", 659, "b1e58593cd31852f7da5c2fc31ddf6135b9c066c0fd9177a4bbe95717083adff"},
	{"generation_config.json", 243, "fdaccbcb02f3e1e7914ccb0f69ebe899071ffd27cf825166d823163e156870f2"},
	{"tokenizer_config.json", 7305, "959e7f1d9a1b7641a6d6ce05ca97b75c7894fcb66cbe5a040406458fb1128ee4"},
	{"tokenizer.json", 7031645, q.TokenizerSHA},
	{"model.safetensors", 988097824, q.SourceSHA},
}

func (a artifact) verify(r io.Reader, dst io.Writer) error {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(r, a.size+1))
	if err != nil {
		return err
	}
	if n != a.size || fmt.Sprintf("%x", h.Sum(nil)) != a.sha {
		return fmt.Errorf("%s: unexpected size or SHA256", a.name)
	}
	return nil
}

func (a artifact) ensure(client *http.Client, dir string) error {
	name := filepath.Join(dir, a.name)
	f, err := os.Open(name)
	if err == nil {
		defer f.Close()
		return a.verify(f, io.Discard)
	}
	if !os.IsNotExist(err) {
		return err
	}
	fmt.Printf("Fetching %s (%d bytes)\n", a.name, a.size)
	resp, err := client.Get(snapshot + a.name)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", a.name, resp.StatusCode)
	}
	out, err := os.CreateTemp(dir, "."+a.name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	err = a.verify(resp.Body, out)
	closed := out.Close()
	if err != nil {
		return err
	}
	if closed != nil {
		return closed
	}
	// Publish only the verified file. Do not replace any existing copy.
	return os.Link(out.Name(), name)
}

func fetch(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Minute}
	for _, a := range sources {
		if err := a.ensure(client, dir); err != nil {
			return err
		}
		fmt.Println("SHA256 OK", a.name)
	}
	return nil
}
