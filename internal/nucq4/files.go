package nucq4

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	DotEFI  = "6854fc1876207aa7a6bd74d140f1e1791f0fd849cce110cffed1410a385b7372"
	PageSHA = "25d21a9846382e1c7f9e03380b77a3f4a8baa74bda668897847528d5e5487ce5"
)

func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func ValidDigest(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func FileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
func WriteNew(path string, b []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// NewDir never appends new measurements to a previous run.
func NewDir(path string) error {
	if path == "" {
		return errors.New("empty output path")
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Clean(path)), 0700); err != nil {
		return err
	}
	return os.Mkdir(path, 0700)
}
