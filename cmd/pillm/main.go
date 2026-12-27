package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/ieee0824/pi-llm/internal/prepare"
	"github.com/ieee0824/pi-llm/internal/replay"
	"github.com/ieee0824/pi-llm/internal/train"
)

const pixelCharUsage = "pillm pixel --chars COUNT [--gate FILE | --recall-weights FILE | [--recall WEIGHT,SCALE] [--dampen]] MODEL_PREFIX PROMPT"

func run(a []string) error {
	if len(a) == 0 || a[0] == "--help" || a[0] == "help" {
		fmt.Println(nucUsage + `
pillm usb [--port DEVICE] [--check | --ping | --replay | --bench | --arm-bench | --kin-bench | --qpu | --load-model MODEL_PREFIX [--recall-weights FILE] | [--cpu] [--length 1..1024] PROMPT]
pillm usb 本:持ち主:太郎 太郎:親:結衣 結衣:場所:玄関 --ask 本:持ち主:親:場所
pillm usb --wm4-bench
pillm usb --sara-bench
pillm usb --sara-check | --sara-audit | --sara-compare
pillm usb --sara-mode MODE [--length COUNT] PROMPT  (see pillm dev status)
pillm queue worker [--resume] | run|submit [--key KEY] JOB.json | wait ID [--timeout 30m]
pillm queue list [--all] | show ID [--json] | logs ID | cancel ID | pause  (see pillm queue --help)
pillm dev [--port DEVICE] status
pillm dev [--port DEVICE] ask [--kv2048 | --kv-fast | --qwen | --qwen-tuned] [--ram] [--length N] [--] PROMPT  (check GPU and select the supported mode)
pillm dev [--port DEVICE] chat [--kv2048 | --kv-fast | --qwen | --qwen-tuned] [--keep-open] [--ram [--delta]] [--reuse] [--length N]  (/length N, /quit, plus /status, /plan and /reload with --ram)
pillm dev sim [--kv2048 | --kv-fast | --qwen | --qwen-tuned] [--prepack] [--length N] [--reuse | [--] PROMPT]  (local QEMU, CPU only, no USB or SD)
  --qwen selects Qwen2.5-Coder-0.5B-Instruct Q4, BF16 KV, 4096 tokens (make qwen-zero).
  --qwen-tuned selects the tuned Q4 image for dev sim, plan, run or ask/chat --ram (make qwen-trio-tuned).
  With --qwen, use --cpu for ARM-only or --trace for token IDs and timings.
  --qwen --sample[=SEED] uses the Coder sampling settings. Default is greedy.
  --qwen --repeat-penalty=1.05 [--repeat-ngram=4] keeps greedy verification (make qwen-trio-penalty).
  --kv2048 selects the K8V7 build (make sarashina-dev-kv2048). With --ram, use the original SD model and send only firmware.
  --kv-fast selects optimized K8V7 attention for 2048 tokens (make sarashina-dev-kv-fast).
  sim uses scalar VFP. On the Pi add --ram for ARM1176 short vectors.
pillm dev [--port DEVICE] stride [PAD]  (stride-probe only)
pillm dev [--port DEVICE] rans audit|0|1|2|3  (rans-probe only)
pillm dev [--port DEVICE] plan [--fresh | --if-changed] [--full | --delta | --sd-model] [--qwen | --qwen-tuned | KERNEL.IMG [MODEL.SFM]]  (read-only estimate)
pillm dev [--port DEVICE] run [--fresh | --if-changed] [--full | --delta | --sd-model] [--qwen | --qwen-tuned | KERNEL.IMG [MODEL.SFM]]  (RAM only)
pillm wm4-read [--partial] WM4PI.LOG
pillm phrase PROMPT | --check
pillm demo kin|mix4 FACT... --ask QUERY [--seed 41|42|43]
pillm demo swaps NAME=COLOR... [--swap A,B ...] --ask NAME [--seed 41|42|43]
pillm report
pillm prepare --help
pillm train --help
pillm pixel [--sample] MODEL_PREFIX PROMPT | pillm pixel [--sample] --bench RUN_DIRECTORY
` + pixelCharUsage + ` (Pixel A, greedy, continuation only)
pillm pixel --compare RUN_DIRECTORY (Metal, train with --curve)
pillm score-kin MODEL.safetensors
pillm test-kin`)
		return nil
	}
	if a[0] == "nuc" {
		return nucCommand(a[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(a) == 2 && a[0] == "score-kin" {
		return scoreKin(a[1])
	}
	if a[0] == "queue" {
		return queueCommand(a[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if a[0] == "demo" {
		return demo(a[1:], os.Stdout)
	}
	if a[0] == "pixel" {
		if len(a) > 1 && a[1] == "--chars" {
			dampen := len(a) > 3 && a[3] == "--dampen"
			if dampen {
				a = append(a[:3:3], a[4:]...)
			} else if len(a) == 8 && a[3] == "--recall" && a[5] == "--dampen" {
				dampen = true
				a = append(a[:5:5], a[6:]...)
			}
			plain := len(a) == 5 && !strings.HasPrefix(a[3], "--")
			hasOption := len(a) == 7 && a[4] != "" && !strings.HasPrefix(a[5], "--")
			withGate := !dampen && hasOption && a[3] == "--gate"
			withRecall := hasOption && a[3] == "--recall"
			withWeights := !dampen && hasOption && a[3] == "--recall-weights" && !strings.HasPrefix(a[4], "--")
			if !plain && !withGate && !withRecall && !withWeights {
				return fmt.Errorf("usage: %s", pixelCharUsage)
			}
			n, err := strconv.Atoi(a[2])
			if err != nil || n < 1 {
				return fmt.Errorf("--chars expects a positive integer")
			}
			var line string
			if withGate {
				line, err = train.PixelCopyText(a[5], a[4], a[6], n)
			} else if withWeights {
				line, err = train.PixelWeightedRecallText(a[5], a[4], a[6], n)
			} else if withRecall {
				w, s, ok := strings.Cut(a[4], ",")
				weight, e1 := strconv.ParseFloat(w, 64)
				scale, e2 := strconv.ParseFloat(s, 64)
				if !ok || e1 != nil || e2 != nil {
					return fmt.Errorf("--recall expects WEIGHT,SCALE")
				}
				if dampen {
					line, err = train.PixelDampedText(a[5], a[6], n, weight, scale)
				} else {
					line, err = train.PixelRecallText(a[5], a[6], n, weight, scale)
				}
			} else if dampen {
				line, err = train.PixelDampedText(a[3], a[4], n, 0, 0)
			} else {
				line, err = train.PixelText(a[3], a[4], n)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(os.Stdout, line)
			return err
		}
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
	if a[0] == "dev" {
		return devCommand(a[1:], os.Stdout)
	}
	if len(a) == 1 && a[0] == "test-kin" {
		return testKin()
	}
	if len(a) == 1 && a[0] == "wm4-fixture" {
		return wm4Fixture()
	}
	if len(a) == 2 && a[0] == "wm4-read" {
		return wm4Read(a[1], os.Stdout, false)
	}
	if len(a) == 3 && a[0] == "wm4-read" && a[1] == "--partial" {
		return wm4Read(a[2], os.Stdout, true)
	}
	if len(a) == 2 && a[0] == "wm4-verify" {
		return verifyWM4Image(a[1])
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
		if exit, ok := err.(queueExit); ok {
			os.Exit(exit.code)
		}
		os.Exit(1)
	}
}
