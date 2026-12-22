//go:build sarafm

package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Pinned Go helper only. The two hashes include unused padding, unlike
// the digest of the inference spans checked by the firmware. Keep only
// the hashes across iterations so the two RAM images need not coexist.
func TestSimBankDeterminism(t *testing.T) {
	project := os.Getenv("SARA_SIM_BANK_TEST")
	if project == "" {
		t.Skip("set SARA_SIM_BANK_TEST to the absolute project root")
	}
	if !filepath.IsAbs(project) {
		t.Fatal("SARA_SIM_BANK_TEST must be absolute")
	}
	a := loadArchive(filepath.Join(project, "build/sarashina/mixed/iso-direct-vocab.sfm"), filepath.Join(project, root), 0)
	defer a.close()
	var refLow, refHigh [32]byte
	for _, workers := range []int{1, 4} {
		d, low, high := simPackedBanks(a, "q4x16", 0, workers)
		if !d.fits() || len(low) != 310373568 || len(high) != 61242368 || d.crc.Sum32() != 0xe6d9b407 {
			t.Fatalf("invalid banks (workers=%d) %d %d %08x", workers, len(low), len(high), d.crc.Sum32())
		}
		l, h := sha256.Sum256(low), sha256.Sum256(high)
		fmt.Printf("workers=%d low=%x high=%x crc=%08x\n", workers, l, h, d.crc.Sum32())
		if workers == 1 {
			refLow, refHigh = l, h
		} else if l != refLow || h != refHigh {
			t.Fatal("different output under parallel decoding")
		}
	}
}
