package dot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"github.com/ieee0824/pi-llm/internal/nucq4/boot"
)

// Require the whole recorded schema, including zero-valued counters and
// booleans. Absent fields must not be mistaken for measured zeroes.
func load(path string, out any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	normalized, err := json.Marshal(out)
	if err != nil {
		return err
	}
	var before, after any
	if json.Unmarshal(raw, &before) != nil || json.Unmarshal(normalized, &after) != nil || !reflect.DeepEqual(before, after) {
		return fmt.Errorf("%s: incomplete or ambiguous record", path)
	}
	return nil
}
func readCase(folder string) ([]row, []byte, error) {
	var rows []row
	if err := load(filepath.Join(folder, "samples.json"), &rows); err != nil {
		return nil, nil, err
	}
	raw, err := os.ReadFile(filepath.Join(folder, "first.f32"))
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 || len(raw) != 4*q4.VocabSize || q4.Digest(raw) != rows[0].First {
		return nil, nil, fmt.Errorf("stored first prediction does not match %s", folder)
	}
	return rows, raw, nil
}

func readRuns(folder string) (measurements, error) {
	data := measurements{EFI: q4.DotEFI, Pages: q4.PageSHA, Samples: series{}, Packed: series{}}
	for file, marker := range map[string]string{
		"vm.log": "Q4_DOT_VM_OK both " + q4.DotEFI, "boot.log": "Q4_VM_OK " + q4.DotEFI,
		"chunks.log":   fmt.Sprintf("%d pages %d bytes %s", q4.Pages, q4.ModelSize, q4.PageSHA),
		"board.log":    "Q4 BATCH candidate " + q4.DotEFI,
		"transfer.log": fmt.Sprintf("Q4 STATUS 1 1 %d %d %d %d 1 0", q4.Pages, q4.Pages, q4.ModelSize, q4.ModelSize),
	} {
		raw, err := os.ReadFile(filepath.Join(folder, file))
		if err != nil {
			return data, err
		}
		lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
		if !slices.Contains(lines, marker) || file == "board.log" && !strings.HasPrefix(lines[len(lines)-1], "Q4_SWITCH_OK ") {
			return data, fmt.Errorf("missing or incomplete check %s", file)
		}
	}
	if err := boot.Receipt([]string{filepath.Join(folder, "transfer.log")}, io.Discard); err != nil {
		return data, fmt.Errorf("transfer.log: %w", err)
	}
	if err := load(filepath.Join(folder, "micro.json"), &data.Micro); err != nil {
		return data, err
	}
	for _, name := range names {
		rows, _, err := readCase(filepath.Join(folder, name))
		if err != nil {
			return data, err
		}
		data.Samples[name] = rows
	}
	winner, _, _, err := choose(data.Samples[dev])
	if err != nil {
		return data, err
	}
	if winner != 1 {
		for _, name := range names[1:] {
			rows, _, err := readCase(filepath.Join(folder, "packed", name))
			if err != nil {
				return data, err
			}
			data.Packed[name] = rows
		}
	}
	return data, nil
}

// Keep the one-record-per-line archive layout for readable diffs. Only
// typed aggregate data is exported, never input text or private contexts.
func writeRows[T any](b *bytes.Buffer, rows []T) error {
	b.WriteString("[\n")
	for i, r := range rows {
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if i > 0 {
			b.WriteString(",\n")
		}
		b.Write(raw)
	}
	b.WriteString("\n]")
	return nil
}
func export(path string, data measurements) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "{\"efi\": %q, \"pages\": %q,\n\"micro\": ", data.EFI, data.Pages)
	if err := writeRows(&b, data.Micro); err != nil {
		return err
	}
	for _, section := range []struct {
		name string
		rows series
	}{{"samples", data.Samples}, {"packed", data.Packed}} {
		fmt.Fprintf(&b, ",\n%q: {\n", section.name)
		first := true
		for _, name := range names {
			if rows, ok := section.rows[name]; ok {
				if !first {
					b.WriteString(",\n")
				}
				first = false
				fmt.Fprintf(&b, "%q: ", name)
				if err := writeRows(&b, rows); err != nil {
					return err
				}
			}
		}
		b.WriteString("\n}")
	}
	b.WriteString("\n}\n")
	if err := q4.WriteNew(path, b.Bytes()); err != nil {
		return err
	}
	var check measurements
	if err := load(path, &check); err != nil {
		return err
	}
	if !reflect.DeepEqual(check, data) {
		return errors.New("export changed the measurements")
	}
	return nil
}
func save(path string, v any) (err error) {
	content, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".dot-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	if _, err = f.Write(append(content, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
