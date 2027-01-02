package dot

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func Run(ctx context.Context, root string, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(out, `nuc-q4 dot report [--input board.json | --from-runs DIR --output FILE]
nuc-q4 dot cases
nuc-q4 dot choose MERGE_DIR
nuc-q4 dot inspect EFI LLVM_BIN
nuc-q4 dot micro NEW_FILE
nuc-q4 dot merge NEW_DIR
nuc-q4 dot {go|rust|routes} NEW_DIR --control MERGE_DIR [--digits]
nuc-q4 dot restore [GUIDE_FILE]`)
		return nil
	}
	op, argv := args[0], args[1:]
	switch op {
	case "micro", "restore":
		if op == "restore" && len(argv) == 0 {
			argv = []string{filepath.Join(root, experiment, "guide.txt")}
		}
		if len(argv) != 1 {
			return fmt.Errorf("dot %s requires one path", op)
		}
		if op == "micro" {
			if err := micro(ctx, argv[0], out, nil); err != nil {
				return err
			}
			fmt.Fprintln(out, "Q4_DOTS_MICRO_OK", len(order()))
		} else {
			if err := restore(ctx, root, argv[0]); err != nil {
				return err
			}
			fmt.Fprintln(out, "Q4_DOTS_RESTORED")
		}
		return nil
	case dev, "go", "rust", "routes":
		if len(argv) == 0 {
			return errors.New("missing output folder")
		}
		f := flag.NewFlagSet("dot "+op, flag.ContinueOnError)
		control := f.String("control", "", "completed development directory")
		digits := f.Bool("digits", false, "additional packed kernel comparison")
		if err := f.Parse(argv[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return errors.New("unexpected argument")
		}
		return bench(ctx, root, op, argv[0], *control, *digits, out)
	case "inspect":
		if len(argv) != 2 {
			return errors.New("dot inspect EFI LLVM_BIN")
		}
		return inspect(ctx, argv[0], argv[1], out)
	case "cases":
		if len(argv) != 0 {
			return errors.New("dot cases takes no arguments")
		}
		v, err := q4.OpenVocab(root, false)
		if err != nil {
			return err
		}
		for _, name := range names {
			req, err := sample(v, name)
			if err != nil {
				return err
			}
			fmt.Fprintln(out, name, len(req.IDs), req.Limit, inputs[name].digest)
		}
		return nil
	case "report":
		f := flag.NewFlagSet("dot report", flag.ContinueOnError)
		input := f.String("input", "", "測定結果のJSON")
		folder := f.String("from-runs", "", "測定ディレクトリ")
		path := f.String("output", "", "集計用の新規ファイル")
		if err := f.Parse(argv); err != nil {
			return err
		}
		if f.NArg() != 0 || (*folder == "") != (*path == "") || *input != "" && *folder != "" {
			return errors.New("choose --input or both --from-runs and --output")
		}
		var m measurements
		var err error
		if *folder != "" {
			m, err = readRuns(*folder)
		} else {
			if *input == "" {
				*input = filepath.Join(root, experiment, "board.json")
			}
			err = load(*input, &m)
		}
		if err != nil {
			return err
		}
		res, err := buildReport(m)
		if err != nil {
			return err
		}
		if *path != "" {
			if err = export(*path, m); err != nil {
				return err
			}
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	case "choose":
		if len(argv) != 1 {
			return errors.New("expected development directory")
		}
		rows, _, err := readCase(argv[0])
		if err != nil {
			return err
		}
		winner, _, _, err := choose(rows)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, winner)
		return err
	default:
		return fmt.Errorf("unknown dot command %q", op)
	}
}
