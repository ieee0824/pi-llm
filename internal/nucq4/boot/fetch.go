package boot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"golang.org/x/sys/unix"
)

// Only the explicit fetch command can acquire missing weights. Do not
// consult machine credentials or expose redirected download URLs in logs.
const source = "https://huggingface.co/ggml-org/Qwen4-35B-A3B-GGUF/resolve/" + revision + "/"

func fetch(ctx context.Context, root string, out io.Writer) error {
	dev, err := cacheDevice()
	if err != nil {
		return err
	}
	dir := "/Volumes/Cache"
	for _, part := range strings.Split(strings.TrimPrefix(q4.Cache, dir+"/"), "/") {
		dir = filepath.Join(dir, part)
		if err = os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || uint64(info.Sys().(*syscall.Stat_t).Dev) != dev {
			return errors.New("expected directory on Cache")
		}
	}
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.User != nil || len(via) >= 10 {
			return errors.New("unexpected model redirect")
		}
		return nil
	}}
	defer client.CloseIdleConnections()
	for i, s := range q4.Shards {
		name := q4.ShardName(i)
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() || info.Size() != s.Size {
				return fmt.Errorf("unexpected existing file %s", name)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return err
		}
		fmt.Fprintln(out, "fetch", name, s.Size)
		if err = download(ctx, client, path, source+name, s.Size, s.SHA, 4<<30); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return checkPages(ctx, dir, filepath.Join(root, pageFile), false, out)
}

func download(ctx context.Context, client *http.Client, path, url string, size int64, digest string, reserve uint64) error {
	tmp := path + ".partial"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_RDWR|os.O_APPEND|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > size || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("unexpected partial file")
	}
	if info.Size() < size {
		var stat unix.Statfs_t
		if err = unix.Fstatfs(int(f.Fd()), &stat); err != nil {
			return err
		}
		free := uint64(stat.Bavail) * uint64(stat.Bsize)
		if free < reserve || free-reserve < uint64(size-info.Size()) {
			return errors.New("insufficient space on Cache")
		}
		if err = receive(ctx, client, url, f, info.Size(), size); err != nil {
			return err
		}
		if err = f.Sync(); err != nil {
			return err
		}
	}
	if err = unchanged(tmp, digest); err != nil {
		return errors.New("incorrect model digest, check the .partial file")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return publish(tmp, path)
}

func receive(ctx context.Context, client *http.Client, url string, dst io.Writer, start, size int64) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(120*time.Second, cancel)
	defer idle.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if start > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", start))
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("model request failed")
	}
	defer resp.Body.Close()
	if start == 0 && resp.StatusCode != 200 || start > 0 && (resp.StatusCode != 206 ||
		resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, size-1, size)) {
		return fmt.Errorf("unexpected download status or range (HTTP %d)", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != size-start {
		return errors.New("wrong download length")
	}
	for remaining := size - start; remaining > 0; {
		n := min(remaining, int64(q4.FrameSize))
		if _, err = io.CopyN(dst, resp.Body, n); err != nil {
			return err
		}
		remaining -= n
		idle.Reset(120 * time.Second)
	}
	var b [1]byte
	if n, e := io.ReadFull(resp.Body, b[:]); n != 0 || e != io.EOF {
		return errors.New("unexpected end of download")
	}
	return nil
}
