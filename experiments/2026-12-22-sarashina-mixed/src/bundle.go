//go:build sarafm

package main

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Seven entries, their 512-byte alignment, and the two closing tar blocks.
const tarReserve = 8192

func fileHash(f io.Reader) string {
	h := sha256.New()
	_, e := io.Copy(h, f)
	check(e)
	return fmt.Sprintf("%x", h.Sum(nil))
}
func bundle(names []string) {
	require(len(names) == 1, "mix bundle name")
	name := names[0]
	dest := path("package")
	check(os.MkdirAll(dest, 0755))
	target := path(name + ".tar")
	tmp, e := os.Create(target + ".part")
	check(e)
	tw := tar.NewWriter(tmp)
	var total int64
	hashes := map[string]string{}
	files := append(deploymentFiles(), "model.sfm")
	for _, n := range files {
		src := filepath.Join(root, n)
		if n == "model.sfm" {
			src = path(name + ".sfm")
		}
		f, err := os.Open(src)
		check(err)
		info, e := f.Stat()
		check(e)
		check(tw.WriteHeader(&tar.Header{Name: n, Size: info.Size(), Mode: 0644, Format: tar.FormatUSTAR}))
		hash := sha256.New()
		size, e := io.Copy(io.MultiWriter(tw, hash), f)
		check(e)
		check(f.Close())
		hashes[n] = fmt.Sprintf("%x", hash.Sum(nil))
		total += size
	}
	check(tw.Close())
	check(tmp.Close())
	ar, e := os.Open(target + ".part")
	check(e)
	st, e := ar.Stat()
	check(e)
	require(st.Size() <= budget && st.Size()-total <= tarReserve, "tar exceeds budget")
	tr := tar.NewReader(ar)
	for _, n := range files {
		info, e := tr.Next()
		check(e)
		require(info.Name == n && info.Typeflag == tar.TypeReg, "archive order")
		targetFile := filepath.Join(dest, n)
		out, e := os.Create(targetFile + ".part")
		check(e)
		_, e = io.Copy(out, tr)
		check(e)
		check(out.Close())
		file, err := os.Open(targetFile + ".part")
		check(err)
		require(fileHash(file) == hashes[n], "digest mismatch %s", n)
		check(file.Close())
		check(os.Rename(targetFile+".part", targetFile))
		fmt.Printf("%s %d %s\n", n, info.Size, hashes[n])
	}
	_, e = tr.Next()
	require(e == io.EOF, "extra tar entry")
	_, e = ar.Seek(0, io.SeekStart)
	check(e)
	fmt.Printf("name=%s data_bytes=%d container_bytes=%d tar_bytes=%d sha256=%s\n", name, total, st.Size()-total, st.Size(), fileHash(ar))
	check(ar.Close())
	check(os.Rename(target+".part", target))
	test := loadArchive(filepath.Join(dest, "model.sfm"), dest, 0)
	test.close()
}
func init() { actions["bundle"] = bundle }
