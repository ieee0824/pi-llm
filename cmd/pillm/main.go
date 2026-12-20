package main

import (
	"fmt"
	"os"

	"github.com/ieee0824/pi-llm/internal/prepare"
	"github.com/ieee0824/pi-llm/internal/replay"
	"github.com/ieee0824/pi-llm/internal/train"
)

func run(a []string) error {
	if len(a) == 0 || a[0] == "--help" || a[0] == "help" {
		fmt.Println(`pillm usb [--port DEVICE] [--check | --ping | --replay | --bench | --arm-bench | --kin-bench | --qpu | --load-model MODEL_PREFIX | [--cpu] [--length 1..1024] PROMPT]
pillm usb 本:持ち主:太郎 太郎:親:結衣 結衣:場所:玄関 --ask 本:持ち主:親:場所
pillm phrase PROMPT | --check
pillm demo kin|mix4 FACT... --ask QUERY [--seed 41|42|43]
pillm demo swaps NAME=COLOR... [--swap A,B ...] --ask NAME [--seed 41|42|43]
pillm report
pillm prepare --help
pillm train --help
pillm pixel [--sample] MODEL_PREFIX PROMPT | pillm pixel [--sample] --bench RUN_DIRECTORY
pillm pixel --compare RUN_DIRECTORY (Metal, train with --curve)
pillm score-kin MODEL.safetensors
pillm test-kin`)
		return nil
	}
	if len(a) == 2 && a[0] == "score-kin" {
		return scoreKin(a[1])
	}
	if a[0] == "demo" {
		return demo(a[1:], os.Stdout)
	}
	if a[0] == "pixel" {
		return train.Pixel(a[1:])
	}
	if a[0] == "train" {
		return train.Run(a[1:])
	}
	if a[0] == "prepare" {
		return prepare.Run(a[1:])
	}
	if len(a) == 1 && a[0] == "report" {
		m, e := loadDiary()
		if e != nil {
			return e
		}
		return replay.Run(m.generate, newPredictor())
	}
	if len(a) == 1 && a[0] == "report-pack" {
		return replay.Pack()
	}
	if len(a) == 1 && a[0] == "pair-data" {
		return pairedData()
	}
	if len(a) == 1 && a[0] == "fixed-pair" {
		return fixedPair()
	}
	if len(a) > 0 && a[0] == "usb" {
		return usb(a[1:])
	}
	if len(a) == 1 && a[0] == "test-kin" {
		return testKin()
	}
	if len(a) == 1 && a[0] == "qemu" {
		return checkImage("build/boot/kernel.img", "Once upon a time there was a little girl named Lily.")
	}
	if len(a) == 3 && a[0] == "qemu" {
		return checkImage(a[1], a[2])
	}
	if len(a) == 2 {
		switch a[0] {
		case "phrase":
			return phrase(a[1])
		case "tables":
			return tables(a[1])
		case "fixture":
			return fixture(a[1])
		}
	}
	return fmt.Errorf("invalid command")
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
