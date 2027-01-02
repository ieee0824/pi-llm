package boot

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const (
	predecessor = "710723c33dfd38dd74d8d6b80e3eb9393d373c4ef94668df5de3af60bc1a90d0"
	bootFile    = "EFI/BOOT/BOOTX64.EFI"
	domain      = "pi-llm/uefi/lanboot/1\x00"
	maxEFI      = 32 << 20
)

func application(path, digest string) ([]byte, error) {
	if !q4.ValidDigest(digest) {
		return nil, errors.New("need a lowercase SHA-256 digest")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	blob, err := io.ReadAll(io.LimitReader(f, maxEFI+1))
	if err != nil {
		return nil, err
	}
	if len(blob) < 65536 || len(blob) > maxEFI || q4.Digest(blob) != digest {
		return nil, errors.New("unexpected EFI digest or size")
	}
	pe := int(binary.LittleEndian.Uint32(blob[60:64]))
	if string(blob[:2]) != "MZ" || pe < 64 || pe > len(blob)-96 || string(blob[pe:pe+6]) != "PE\x00\x00\x64\x86" ||
		string(blob[pe+24:pe+26]) != "\x0b\x02" || string(blob[pe+92:pe+94]) != "\x0a\x00" ||
		!bytes.Contains(blob, []byte("READY pillm-nuc/1")) || !bytes.Contains(blob, []byte("NUC RAM waiting for model")) {
		return nil, errors.New("not a pi-llm x64 RAM EFI")
	}
	return blob, nil
}

var features = strings.Fields("Q8 JOINT BLOCK4 EXPERT MIXER DECODE STREAM DENSE LINE STRIDE EMIT")

func candidate(root, path, sha string) ([]byte, error) {
	blob, err := application(path, sha)
	if err != nil {
		return nil, err
	}
	table, err := manifest(root)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(blob, table) {
		return nil, errors.New("EFI has a different page manifest")
	}
	for _, name := range features {
		if !bytes.Contains(blob, []byte("Q4 "+name+" 1")) {
			return nil, fmt.Errorf("missing guest capability %s", name)
		}
	}
	for _, marker := range []string{
		"Q4 SMP 2", "Q4 PREFIX ", "Q4 PREFILL ", "Q4 PHASE ", "Q4 JOINT LAST ", "Q4 EXPERT LAST ",
		"Q4 MIXER LAST ", "Q4 DECODE LAST ", "Q4 STREAM INFO ", "Q4 EMIT LAST ", "Q4 LIMITS ",
		"Q4 SESSION 1 2", "Q4 SESSION READY", "Q4 QSA ", "QSA LAST", "Q4 OPT ", "OPT LAST",
		"Q4 SPEC ", "SPEC LAST", "Q4 DRAFT 1 3", "Q4 invalid offer", "Q4 BATCH ", "Q4 input probe",
		"Q4 GUIDE 1 ", "Q4 INDEX 1 ", "Q4 DOT LAST ",
	} {
		if !bytes.Contains(blob, []byte(marker)) {
			return nil, fmt.Errorf("missing EFI marker %q", marker)
		}
	}
	return blob, nil
}

// The existing paired key is a raw Ed25519 seed in an owner-only directory.
// Do not import key bytes into command-line arguments, environment or logs.
func signer(dir string) (ed25519.PrivateKey, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	private := func(i os.FileInfo) bool {
		return i.Mode().Perm()&0077 == 0 && int(i.Sys().(*syscall.Stat_t).Uid) == os.Getuid()
	}
	if !info.IsDir() || !private(info) {
		return nil, errors.New("expected private key directory (0700)")
	}
	f, err := os.OpenFile(filepath.Join(dir, "private"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != ed25519.SeedSize || info.Sys().(*syscall.Stat_t).Nlink != 1 || !private(info) {
		return nil, errors.New("expected private signing key (0600)")
	}
	var seed [ed25519.SeedSize]byte
	defer clear(seed[:])
	if _, err = io.ReadFull(f, seed[:]); err != nil {
		return nil, err
	}
	pub, err := os.ReadFile(filepath.Join(dir, "public"))
	if err != nil {
		return nil, err
	}
	key := ed25519.NewKeyFromSeed(seed[:])
	if !bytes.Equal(key.Public().(ed25519.PublicKey), pub) {
		clear(key)
		return nil, errors.New("pairing keys do not match")
	}
	return key, nil
}
func challenge(q *q4.Channel, key ed25519.PrivateKey) ([]byte, error) {
	line, err := q.Line()
	if err != nil {
		return nil, err
	}
	fields := strings.Split(line, " ")
	if len(fields) != 4 || fields[0] != "READY" || fields[1] != "pillm-lanboot/1" || !q4.ValidDigest(fields[2]) || !q4.ValidDigest(fields[3]) ||
		fields[2] == strings.Repeat("0", 64) {
		return nil, errors.New("unrecognized launcher or invalid challenge")
	}
	if fields[3] != hex.EncodeToString(key.Public().(ed25519.PublicKey)) {
		return nil, errors.New("different NUC pairing")
	}
	return hex.DecodeString(fields[2])
}
func sendEFI(q *q4.Channel, key ed25519.PrivateKey, blob []byte) error {
	nonce, err := challenge(q, key)
	if err != nil {
		return err
	}
	prefix := binary.LittleEndian.AppendUint32(nil, uint32(len(blob)))
	hash := sha256.Sum256(blob)
	prefix = append(prefix, hash[:]...)
	msg := append(append([]byte(domain), nonce...), prefix...)
	header := append(prefix, ed25519.Sign(key, msg)...)
	if err = q.WriteAll(header); err != nil {
		return err
	}
	if err = q.Expect(fmt.Sprint("SEND efi ", len(blob))); err != nil {
		return err
	}
	if err = q.WriteAll(blob); err != nil {
		return err
	}
	return q.Expect(fmt.Sprintf("VERIFIED %x", hash))
}
func preflight(root, efi, sha string) (ed25519.PrivateKey, []byte, error) {
	blob, err := candidate(root, efi, sha)
	if err != nil {
		return nil, nil, err
	}
	// A switch releases resident RAM. Refuse before QUIT unless all three
	// originals are present on the external Cache volume.
	m, err := openModel(q4.Cache, nil, true)
	if err != nil {
		return nil, nil, err
	}
	defer m.close()
	if err = m.layout(io.Discard); err != nil {
		return nil, nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	key, err := signer(filepath.Join(home, "Library/Application Support/pi-llm/lanboot"))
	return key, blob, err
}
