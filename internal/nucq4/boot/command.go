package boot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func Run(ctx context.Context, root string, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(out, `nuc-q4 boot fetch
nuc-q4 boot chunks [FOLDER MANIFEST [--create]]
nuc-q4 boot catalogue [FOLDER]
nuc-q4 boot receipt TRANSFER_LOG...
nuc-q4 boot transfer NEW_LOG
nuc-q4 boot resident
nuc-q4 boot check EFI SHA256 [--image-only]
nuc-q4 boot vm EFI SHA256 NEW_DIR --old OLD_EFI [--only qemu|bochs] [--bochs DIR] [--resume]
nuc-q4 boot verify STAGE KEYS EFI SHA256 NEW_CONSOLE NEW_LOG
nuc-q4 boot start EFI SHA256 NEW_LOG
nuc-q4 boot switch EFI SHA256 NEW_LOG`)
		return nil
	}
	op, a := args[0], args[1:]
	switch op {
	case "vm":
		return runVM(ctx, root, a, out)
	case "check":
		if len(a) == 3 && a[2] == "--image-only" {
			if _, err := candidate(root, a[0], a[1]); err != nil {
				return err
			}
			fmt.Fprintln(out, "Q4 EFI image OK", a[1])
			return nil
		}
		if len(a) != 2 {
			return errors.New("expected EFI SHA256 [--image-only]")
		}
		key, _, err := preflight(root, a[0], a[1])
		clear(key)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "Q4 BATCH preflight OK", a[1])
		return nil
	case "verify":
		if len(a) != 6 {
			return errors.New("expected STAGE KEYS EFI SHA256 NEW_CONSOLE NEW_LOG")
		}
		key, err := signer(a[1])
		if err != nil {
			return err
		}
		defer clear(key)
		return resumeVM(ctx, root, a[0], key, a[2], a[3], a[4], a[5], out)
	case "start", "switch":
		if len(a) != 3 {
			return errors.New("expected EFI SHA256 NEW_LOG")
		}
		if err := launchBoard(ctx, root, a[0], a[1], a[2], op == "start"); err != nil {
			return err
		}
		fmt.Fprintln(out, "Q4 guest verified, detached, ready for transfer")
		return nil
	case "fetch":
		if len(a) != 0 {
			return errors.New("boot fetch takes no arguments")
		}
		return fetch(ctx, root, out)
	case "catalogue":
		if len(a) > 1 {
			return errors.New("boot catalogue [FOLDER]")
		}
		dir := q4.Cache
		if len(a) == 1 {
			dir = a[0]
		}
		return checkCatalogue(root, dir, out)
	case "receipt":
		return Receipt(a, out)
	case "transfer":
		if len(a) != 1 {
			return errors.New("boot transfer NEW_LOG")
		}
		return transfer(ctx, root, a[0], out)
	case "resident":
		if len(a) != 0 {
			return errors.New("boot resident takes no arguments")
		}
		if err := resident(ctx, out); err != nil {
			return err
		}
		fmt.Fprintln(out, "INPUT_RESIDENT_OK")
		return nil
	case "chunks":
		if len(a) == 0 {
			return checkPages(ctx, q4.Cache, filepath.Join(root, pageFile), false, out)
		}
		if len(a) != 2 && !(len(a) == 3 && a[2] == "--create") {
			return errors.New("expected FOLDER MANIFEST [--create]")
		}
		return checkPages(ctx, a[0], a[1], len(a) == 3, out)
	default:
		return fmt.Errorf("unknown boot command %q", op)
	}
}
