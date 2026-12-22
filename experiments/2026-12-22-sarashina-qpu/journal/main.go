// Prepare a file on the Mac or read the transcript copied back from a Pi.
// Do not pass a raw device. No code here changes an existing file.
package main

import (
	"fmt"
	"os"

	"github.com/ieee0824/pi-llm/internal/saralog"
)

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("use journal blank|read PATH")
	}
	switch args[0] {
	case "blank":
		f, e := os.OpenFile(args[1], os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
		if e != nil {
			return e
		}
		if _, e = f.Write(saralog.Blank()); e != nil {
			_ = f.Close()
			return e
		}
		return f.Close()
	case "read":
		b, e := os.ReadFile(args[1])
		if e != nil {
			return e
		}
		rows, e := saralog.Read(b)
		if e != nil {
			return e
		}
		for i, row := range rows {
			fmt.Print(row.Text)
			if row.Failed {
				return fmt.Errorf("device reported an error in slot %d", i)
			}
		}
		if len(rows) != saralog.Slots {
			return fmt.Errorf("recorded %d/%d", len(rows), saralog.Slots)
		}
		fmt.Println("COMPLETE trials=18")
		return nil
	default:
		return fmt.Errorf("unknown subcommand")
	}
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
