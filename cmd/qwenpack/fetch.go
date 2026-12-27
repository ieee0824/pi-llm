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

const snapshot15 = "https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct/resolve/2e1fd397ee46e1388853d2af2c993145b0f1098a/"

const snapshot3 = "https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct/resolve/488639f1ff808d1d3d0ba301aef8c11461451ec5/"

type artifact struct {
	name string
	size int64
	sha  string
}

// Only immutable data files from the pinned models. All use exactly the
// same tokenizer. Fetch data files only, without upstream scripts.
var (
	qwenLicense     = artifact{"LICENSE", 11343, "832dd9e00a68dd83b3c3fb9f5588dad7dcf337a0db50f7d9483f310cd292e92e"}
	tokenizerConfig = artifact{"tokenizer_config.json", 7305, "959e7f1d9a1b7641a6d6ce05ca97b75c7894fcb66cbe5a040406458fb1128ee4"}
	tokenizerData   = artifact{"tokenizer.json", 7031645, q.TokenizerSHA}
	sources         = []artifact{
		qwenLicense,
		{"config.json", 659, "b1e58593cd31852f7da5c2fc31ddf6135b9c066c0fd9177a4bbe95717083adff"},
		{"generation_config.json", 243, "fdaccbcb02f3e1e7914ccb0f69ebe899071ffd27cf825166d823163e156870f2"},
		tokenizerConfig, tokenizerData,
		{"model.safetensors", 988097824, q.SourceSHA},
	}
)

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

func (a artifact) ensure(client *http.Client, base, dir string) error {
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
	resp, err := client.Get(base + a.name)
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

func fetch(profile q.Profile, dir string) error {
	base, files := snapshot, sources
	switch profile {
	case q.Coder05:
	case q.Coder15:
		base = snapshot15
		files = []artifact{
			qwenLicense,
			{"config.json", 660, "88f9a17863c05fb313515d2ff74b1098e0c35579f99068e32beda00618508ae0"},
			{"generation_config.json", 242, "1a628a5775bc69cde01c6749a531150ca4d3189652c618a174f7077923acf3b1"},
			tokenizerConfig, tokenizerData,
			{"model.safetensors", 3087467144, q.Source15SHA},
		}
	case q.Coder3:
		base = snapshot3
		files = []artifact{
			{"LICENSE", 7388, "ef52482bb785733093dc9a2e8edd8e764c77d12d8e9d8f10a80c9b547d32d0f9"},
			{"config.json", 661, "8f85440a3222d18772e964b1ef0b4b1574a1c5e6260c99aa23fcddd05c28b8ae"},
			{"generation_config.json", 243, "fdaccbcb02f3e1e7914ccb0f69ebe899071ffd27cf825166d823163e156870f2"},
			tokenizerConfig, tokenizerData,
			{"model.safetensors.index.json", 35581, q.Index3SHA},
			{q.Shard3A, 4957560304, q.Source3ASHA},
			{q.Shard3B, 1214366696, q.Source3BSHA},
		}
	default:
		return fmt.Errorf("unsupported Qwen profile %d", profile)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Minute}
	for _, a := range files {
		if err := a.ensure(client, base, dir); err != nil {
			return err
		}
		fmt.Println("SHA256 OK", a.name)
	}
	return nil
}
