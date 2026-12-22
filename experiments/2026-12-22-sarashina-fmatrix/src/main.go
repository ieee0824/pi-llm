//go:build sarafm

package main

import "os"

func main() {
	if len(os.Args) < 3 {
		panic("usage: sarafm dictionary|pack|verify|sweep <dir> ... | quality <dir> <pairs.tsv> [sweep] | confirm <dir> <pairs.tsv> <output-dir>")
	}
	if os.Args[1] == "confirm" && len(os.Args) == 5 {
		evaluate(os.Args[2], os.Args[3], os.Args[4], append([]int{0, 32, -1}, widths...))
		return
	}
	if os.Args[1] == "quality" {
		if len(os.Args) != 4 && (len(os.Args) != 5 || os.Args[4] != "sweep") {
			panic("quality <dir> <pairs.tsv> [sweep]")
		}
		groups := []int{0, 32, -1}
		if len(os.Args) == 5 {
			groups = append(groups, widths...)
		}
		evaluate(os.Args[2], os.Args[3], os.Args[2], groups)
		return
	}
	for _, p := range os.Args[2:] {
		switch os.Args[1] {
		case "dictionary":
			dictionary(p)
		case "pack":
			pack(p)
		case "verify":
			verify(p)
		case "sweep":
			sweep(p)
		default:
			panic("unknown command")
		}
	}
}
