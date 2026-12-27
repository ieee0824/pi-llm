PROMPT ?= Once upon a time
export PROMPT
LD_LLD ?= $(shell command -v ld.lld || echo /opt/homebrew/opt/lld@20/bin/ld.lld)
ARM = --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard
.PHONY: all run check
all: check
	$(PILLM) tables en > build/tables.h
	clang $(ARM) -O3 -ffreestanding -fno-math-errno -Wall -Wextra -c infer.c -o build/infer.o
	clang $(ARM) -c start.S -o build/start.o
	$(LD_LLD) -T link.ld build/start.o build/infer.o -o build/kernel.elf
	llvm-objcopy -O binary build/kernel.elf build/boot/kernel.img
	cp config.txt build/boot/

check:
	mkdir -p build/boot
	@for f in stories260K.bin tok512.bin; do test -f build/$$f || curl -fsSL https://huggingface.co/karpathy/tinyllamas/resolve/main/stories260K/$$f -o build/$$f || exit 1; done
	@for f in bootcode.bin start.elf fixup.dat LICENCE.broadcom; do test -f build/boot/$$f || curl -fsSL https://raw.githubusercontent.com/raspberrypi/firmware/master/boot/$$f -o build/boot/$$f || exit 1; done
	shasum -a 256 -c SHA256SUMS

run: all
	qemu-system-arm -M raspi0 -display none -serial stdio -bios build/boot/kernel.img

.PHONY: test
test: all
	$(PILLM) qemu

.PHONY: test-prompt
test-prompt: all
	$(PILLM) fixture en
	clang $(ARM) -O3 -ffreestanding -fno-math-errno -Wall -Wextra -c test_prompt.c -o build/test_prompt.o
	$(LD_LLD) -T link.ld build/start.o build/test_prompt.o -o build/test_prompt.elf
	llvm-objcopy -O binary build/test_prompt.elf build/test_prompt.img
	$(PILLM) qemu build/test_prompt.img "A little robot lived in Tokyo and wanted to find a friend."

.PHONY: ja test-ja
JAFLAGS = $(ARM) -DJAPANESE -O3 -ffreestanding -fno-math-errno -Wall -Wextra
ja:
	mkdir -p build/ja
	$(PILLM) tables ja > build/ja/tables.h
	clang $(JAFLAGS) -c infer.c -o build/ja/infer.o
	clang $(ARM) -DJAPANESE -c start.S -o build/ja/start.o
	$(LD_LLD) -T link.ld build/ja/start.o build/ja/infer.o -o build/ja/kernel.elf
	llvm-objcopy -O binary build/ja/kernel.elf build/ja/kernel.img

test-ja: ja
	$(PILLM) qemu build/ja/kernel.img "むかしむかし、あるところに、"
	$(PILLM) fixture ja
	clang $(JAFLAGS) -c test_prompt.c -o build/ja/test_prompt.o
	$(LD_LLD) -T link.ld build/ja/start.o build/ja/test_prompt.o -o build/ja/test_prompt.elf
	llvm-objcopy -O binary build/ja/test_prompt.elf build/ja/test_prompt.img
	$(PILLM) qemu build/ja/test_prompt.img "ある日、小さなロボットは森の中で青い花を見つけました。"

.PHONY: wm test-wm
WMFLAGS = $(JAFLAGS) -DWHITEMATTER
wm:
	mkdir -p build/wm
	$(PILLM) tables wm > build/wm/tables.h
	clang $(WMFLAGS) -c infer.c -o build/wm/infer.o
	clang $(ARM) -DWHITEMATTER -c start.S -o build/wm/start.o
	$(LD_LLD) -T link.ld build/wm/start.o build/wm/infer.o -o build/wm/kernel.elf
	llvm-objcopy -O binary build/wm/kernel.elf build/wm/kernel.img

test-wm: wm
	$(PILLM) qemu build/wm/kernel.img "ある日、小さなロボットは"
	$(PILLM) fixture wm
	clang $(WMFLAGS) -c test_prompt.c -o build/wm/test_prompt.o
	$(LD_LLD) -T link.ld build/wm/start.o build/wm/test_prompt.o -o build/wm/test_prompt.elf
	llvm-objcopy -O binary build/wm/test_prompt.elf build/wm/test_prompt.img
	$(PILLM) qemu build/wm/test_prompt.img "昔々、あるところに、宇宙飛行士がいました。ある日、"
	clang $(WMFLAGS) -c test_wm.c -o build/wm/test_wm.o
	$(LD_LLD) -T link.ld build/wm/start.o build/wm/test_wm.o -o build/wm/reference.elf
	llvm-objcopy -O binary build/wm/reference.elf build/wm/reference.img
	$(PILLM) qemu build/wm/reference.img "検証"

.PHONY: score-wm
score-wm: wm
	clang -O3 -ffp-contract=off -DHOST_SCORE -DJAPANESE -DWHITEMATTER -isysroot /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk -fuse-ld=/Library/Developer/CommandLineTools/usr/bin/ld ja/score_wm.c -o build/wm/score
	build/wm/score < ja/wm/validation.u16

.PHONY: fast test-fast
FASTFLAGS = $(WMFLAGS) -DARM_FAST
fast:
	mkdir -p build/fast build/wm
	$(PILLM) tables wm > build/wm/tables.h
	clang $(FASTFLAGS) -c infer.c -o build/fast/infer.o
	clang $(ARM) -DWHITEMATTER -c start.S -o build/fast/start.o
	clang $(ARM) -c dual.S -o build/fast/dual.o
	clang $(ARM) -c cache.S -o build/fast/cache.o
	$(LD_LLD) -T link.ld build/fast/start.o build/fast/infer.o build/fast/cache.o build/fast/dual.o -o build/fast/kernel.elf
	llvm-objcopy -O binary build/fast/kernel.elf build/fast/kernel.img

test-fast: fast
	$(PILLM) qemu build/fast/kernel.img "ある日、小さなロボットは"
	clang $(FASTFLAGS) -DBENCH_TEST -c infer.c -o build/fast/bench.o
	$(LD_LLD) -T link.ld build/fast/start.o build/fast/bench.o build/fast/cache.o build/fast/dual.o -o build/fast/bench.elf
	llvm-objcopy -O binary build/fast/bench.elf build/fast/bench.img
	$(PILLM) qemu build/fast/bench.img bench
	clang $(FASTFLAGS) -c test_dual.c -o build/fast/dual_test.o
	$(LD_LLD) -T link.ld build/fast/start.o build/fast/dual_test.o build/fast/cache.o build/fast/dual.o -o build/fast/dual_test.elf
	llvm-objcopy -O binary build/fast/dual_test.elf build/fast/dual_test.img
	$(PILLM) qemu build/fast/dual_test.img "dual: 400 scalar matches"
	$(PILLM) fixture wm
	clang $(FASTFLAGS) -c test_prompt.c -o build/fast/test_prompt.o
	$(LD_LLD) -T link.ld build/fast/start.o build/fast/test_prompt.o build/fast/cache.o build/fast/dual.o -o build/fast/test_prompt.elf
	llvm-objcopy -O binary build/fast/test_prompt.elf build/fast/test_prompt.img
	$(PILLM) qemu build/fast/test_prompt.img "昔々、あるところに、宇宙飛行士がいました。ある日、"

.PHONY: ten test-ten
TENFLAGS = $(FASTFLAGS) -DTEN
TENLINK = $(LD_LLD) --defsym=large_image=1 -T link.ld build/ten/start.o build/ten/cache.o build/ten/dual.o
ten:
	mkdir -p build/ten
	$(PILLM) tables ten > build/ten/tables.h
	clang $(TENFLAGS) -fstack-usage -c infer.c -o build/ten/infer.o
	clang $(ARM) -DTEN -c start.S -o build/ten/start.o
	clang $(ARM) -c dual.S -o build/ten/dual.o
	clang $(ARM) -DTEN -c cache.S -o build/ten/cache.o
	$(TENLINK) build/ten/infer.o -o build/ten/kernel.elf
	llvm-objcopy -O binary build/ten/kernel.elf build/ten/kernel.img

test-ten: ten
	$(PILLM) fixture ten
	clang $(TENFLAGS) -c test_prompt.c -o build/ten/custom.o
	$(TENLINK) build/ten/custom.o -o build/ten/custom.elf
	llvm-objcopy -O binary build/ten/custom.elf build/ten/custom.img
	clang $(TENFLAGS) -c test_wm.c -o build/ten/reference.o
	$(TENLINK) build/ten/reference.o -o build/ten/reference.elf
	llvm-objcopy -O binary build/ten/reference.elf build/ten/reference.img
	$(PILLM) qemu build/ten/kernel.img "ある日、小さなロボットは"
	$(PILLM) qemu build/ten/custom.img "ある日、小さなロボットは新しいコンピューターを組み立てました。"
	$(PILLM) qemu build/ten/reference.img "検証"

.PHONY: score-ten
score-ten: ten
	clang -O3 -ffp-contract=off -DHOST_SCORE -DJAPANESE -DWHITEMATTER -DTEN -isysroot /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk -fuse-ld=/Library/Developer/CommandLineTools/usr/bin/ld ja/score_wm.c -o build/ten/score
	build/ten/score < ja/ten/validation.u16

.PHONY: hundred test-hundred
HUNDREDFLAGS = $(FASTFLAGS) -DTEN -DHUNDRED
HUNDREDLINK = $(LD_LLD) --defsym=hundred_image=1 -T link.ld build/hundred/start.o build/hundred/cache.o build/hundred/dual.o
hundred:
	mkdir -p build/hundred
	$(PILLM) tables hundred > build/hundred/tables.h
	clang $(HUNDREDFLAGS) -fstack-usage -c infer.c -o build/hundred/infer.o
	clang $(ARM) -DTEN -DHUNDRED -c start.S -o build/hundred/start.o
	clang $(ARM) -c dual.S -o build/hundred/dual.o
	clang $(ARM) -DTEN -DHUNDRED -c cache.S -o build/hundred/cache.o
	$(HUNDREDLINK) build/hundred/infer.o -o build/hundred/kernel.elf
	llvm-objcopy -O binary build/hundred/kernel.elf build/hundred/kernel.img

test-hundred: hundred
	$(PILLM) fixture hundred
	clang $(HUNDREDFLAGS) -c test_prompt.c -o build/hundred/custom.o
	$(HUNDREDLINK) build/hundred/custom.o -o build/hundred/custom.elf
	llvm-objcopy -O binary build/hundred/custom.elf build/hundred/custom.img
	clang $(HUNDREDFLAGS) -c test_wm.c -o build/hundred/reference.o
	$(HUNDREDLINK) build/hundred/reference.o -o build/hundred/reference.elf
	llvm-objcopy -O binary build/hundred/reference.elf build/hundred/reference.img
	$(PILLM) qemu build/hundred/kernel.img "吾輩は猫である。"
	$(PILLM) qemu build/hundred/custom.img "ある日、小さなロボットは新しいコンピューターを組み立てました。"
	$(PILLM) qemu build/hundred/reference.img "検証"

PAIRFLAGS = -O3 -mcpu=apple-m2 -ffp-contract=off -DHOST_SCORE -DJAPANESE -DWHITEMATTER -DTEN -DHUNDRED -isysroot /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk -fuse-ld=/Library/Developer/CommandLineTools/usr/bin/ld
.PHONY: score-original score-merged
score-original:
	mkdir -p build/hundred
	$(PILLM) tables hundred > build/hundred/tables.h
	clang $(PAIRFLAGS) ja/score_pair.c -o build/hundred/pair
	build/hundred/pair < $(PAIR_EVAL) > build/hundred/paired.log
	tail -1 build/hundred/paired.log
score-merged:
	mkdir -p build/merged
	$(PILLM) tables merged > build/merged/tables.h
	clang $(PAIRFLAGS) -DMERGED ja/score_pair.c -o build/merged/pair
	build/merged/pair < $(PAIR_EVAL) > build/merged/paired.log
	tail -1 build/merged/paired.log

.PHONY: merged test-merged
MERGEDFLAGS = $(FASTFLAGS) -DTEN -DHUNDRED -DMERGED
MERGEDLINK = $(LD_LLD) --defsym=hundred_image=1 -T link.ld build/merged/start.o build/merged/cache.o build/merged/dual.o
merged:
	mkdir -p build/merged
	$(PILLM) tables merged > build/merged/tables.h
	clang $(MERGEDFLAGS) -fstack-usage -c infer.c -o build/merged/infer.o
	clang $(ARM) -DTEN -DHUNDRED -DMERGED -c start.S -o build/merged/start.o
	clang $(ARM) -c dual.S -o build/merged/dual.o
	clang $(ARM) -DTEN -DHUNDRED -DMERGED -c cache.S -o build/merged/cache.o
	$(MERGEDLINK) build/merged/infer.o -o build/merged/kernel.elf
	llvm-objcopy -O binary build/merged/kernel.elf build/merged/kernel.img

test-merged: merged
	$(PILLM) fixture merged
	clang $(MERGEDFLAGS) -c test_prompt.c -o build/merged/custom.o
	$(MERGEDLINK) build/merged/custom.o -o build/merged/custom.elf
	llvm-objcopy -O binary build/merged/custom.elf build/merged/custom.img
	clang $(MERGEDFLAGS) -c test_wm.c -o build/merged/reference.o
	$(MERGEDLINK) build/merged/reference.o -o build/merged/reference.elf
	llvm-objcopy -O binary build/merged/reference.elf build/merged/reference.img
	$(PILLM) qemu build/merged/kernel.img "吾輩は猫である。"
	$(PILLM) qemu build/merged/custom.img "ある日、小さなロボットは新しいコンピューターを組み立てました。"
	$(PILLM) qemu build/merged/reference.img "検証"

.PHONY: fixed-pair
fixed-pair: hundred merged
	clang $(HUNDREDFLAGS) -DFIXED_BENCH -c infer.c -o build/hundred/fixed.o
	$(HUNDREDLINK) build/hundred/fixed.o -o build/hundred/fixed.elf
	llvm-objcopy -O binary build/hundred/fixed.elf build/hundred/fixed.img
	clang $(MERGEDFLAGS) -DFIXED_BENCH -c infer.c -o build/merged/fixed.o
	$(MERGEDLINK) build/merged/fixed.o -o build/merged/fixed.elf
	llvm-objcopy -O binary build/merged/fixed.elf build/merged/fixed.img
	$(PILLM) fixed-pair
.PHONY: score-fold
score-fold:
	mkdir -p build/merged/fold
	$(PILLM) tables merged > build/merged/tables.h
	clang $(PAIRFLAGS) -DMERGED -DFOLD_ONLY ja/score_pair.c -o build/merged/fold/pair
	build/merged/fold/pair < $(PAIR_EVAL) > build/merged/fold/paired.log
	tail -1 build/merged/fold/paired.log

.PHONY: kin
KIN_WEIGHTS ?= ja/kin/wm_42.safetensors
kin:
	mkdir -p build/kinpi
	PI_LLM_KIN_WEIGHTS="$(KIN_WEIGHTS)" $(PILLM) tables kin > build/kinpi/model.h.tmp && mv build/kinpi/model.h.tmp build/kinpi/model.h
	clang $(ARM) -DKIN -O3 -ffreestanding -fno-math-errno -Wall -Wextra -c kin.c -o build/kinpi/kin.o
	clang $(ARM) -DKIN -c start.S -o build/kinpi/start.o
	clang $(ARM) -c cache.S -o build/kinpi/cache.o
	$(LD_LLD) -T link.ld build/kinpi/start.o build/kinpi/kin.o build/kinpi/cache.o -o build/kinpi/kernel.elf
	llvm-objcopy -O binary build/kinpi/kernel.elf build/kinpi/kernel.img

PILLM = build/pillm
.PHONY: cli test-kin
cli: $(PILLM)
$(PILLM): go.mod go.sum $(wildcard cmd/pillm/*.go internal/train/*.go internal/prepare/*.go internal/prepare/*.json internal/replay/*.go internal/replay/*.html internal/saralog/*.go internal/qwen/*.go internal/piqueue/*.go)
	mkdir -p build
	CGO_ENABLED=0 go build -buildvcs=false -o $@ ./cmd/pillm

all ja wm fast ten hundred merged kin score-original score-merged score-fold: | cli
test-kin: kin
	$(PILLM) test-kin

WM4DIR = build/hundred-compression
WM4SRC = ja/hundred/score_compression.c
.PHONY: wm4-host wm4-tools
wm4-host: cli
	mkdir -p $(WM4DIR) build/hundred build/merged
	$(PILLM) tables hundred > build/hundred/tables.h
	$(PILLM) tables merged > build/merged/tables.h
	clang $(PAIRFLAGS) $(WM4SRC) -o $(WM4DIR)/score
	clang $(PAIRFLAGS) -DMERGED $(WM4SRC) -o $(WM4DIR)/score-fold
wm4-tools: wm4-host
	clang $(PAIRFLAGS) -DWM4 $(WM4SRC) -o $(WM4DIR)/packed
	clang $(PAIRFLAGS) -DWM4 -DMERGED $(WM4SRC) -o $(WM4DIR)/packed-fold
	CGO_ENABLED=0 go build -buildvcs=false -o $(WM4DIR)/wmcompress ./cmd/wmcompress

WM4_MODEL ?= Q4-row
WM4_FOLD = $(if $(filter F%,$(WM4_MODEL)),-DMERGED)
WM4_KIND = $(if $(WM4_FOLD),merged,hundred)
WM4_BUILD = $(WM4DIR)/$(WM4_MODEL)/$(WM4_KIND)
.PHONY: wm4-image test-wm4
wm4-image: cli
	test -f $(WM4DIR)/$(WM4_MODEL).wm4
	mkdir -p $(WM4_BUILD) build/$(WM4_KIND)
	$(PILLM) tables $(WM4_KIND) > build/$(WM4_KIND)/tables.h
	clang $(HUNDREDFLAGS) -DWM4 $(WM4_FOLD) -fstack-usage -c infer.c -o $(WM4_BUILD)/infer.o
	clang $(ARM) -DTEN -DHUNDRED -DWM4 -DWM4_FILE='"$(WM4DIR)/$(WM4_MODEL).wm4"' -c start.S -o $(WM4_BUILD)/start.o
	clang $(ARM) -DTEN -DHUNDRED -c cache.S -o $(WM4_BUILD)/cache.o
	$(LD_LLD) --defsym=hundred_image=1 -T link.ld $(WM4_BUILD)/start.o $(WM4_BUILD)/cache.o $(WM4_BUILD)/infer.o -o $(WM4_BUILD)/kernel.elf
	llvm-objcopy -O binary $(WM4_BUILD)/kernel.elf $(WM4_BUILD)/kernel.img
test-wm4: wm4-image
	$(PILLM) qemu $(WM4_BUILD)/kernel.img "吾輩は猫である。"

WM4_CMP = $(WM4DIR)/compare/hundred
WM4_CMP_FLAGS = $(HUNDREDFLAGS) -DWM4 -DWM4_COMPARE -DPIXEL_CLOCKS=1 -DPIXEL_BOOST=1
WM4_CMP_LINK = $(LD_LLD) --defsym=hundred_image=1 -T link.ld $(WM4_CMP)/start.o $(WM4_CMP)/cache.o
.PHONY: wm4-compare test-wm4-compare
wm4-compare: wm4-tools
	mkdir -p $(WM4_CMP)
	$(WM4DIR)/wmcompress bank
	clang $(WM4_CMP_FLAGS) -fstack-usage -c infer.c -o $(WM4_CMP)/infer.o
	clang $(ARM) -DTEN -DHUNDRED -DWM4 -DWM4_COMPARE -DWM4_FILE='"$(WM4DIR)/Q4-row.wm4"' -c start.S -o $(WM4_CMP)/start.o
	clang $(ARM) -DTEN -DHUNDRED -c cache.S -o $(WM4_CMP)/cache.o
	$(WM4_CMP_LINK) $(WM4_CMP)/infer.o -o $(WM4_CMP)/kernel.elf
	llvm-objcopy -O binary $(WM4_CMP)/kernel.elf $(WM4_CMP)/kernel.img
test-wm4-compare: wm4-compare
	$(PILLM) qemu $(WM4_CMP)/kernel.img "吾輩は猫である。"
	$(WM4DIR)/wmcompress check-boot compare
	clang $(WM4_CMP_FLAGS) -c ja/hundred/test_compare.c -o $(WM4_CMP)/test.o
	$(WM4_CMP_LINK) $(WM4_CMP)/test.o -o $(WM4_CMP)/test.elf
	llvm-objcopy -O binary $(WM4_CMP)/test.elf $(WM4_CMP)/test.img
	$(PILLM) wm4-verify $(WM4_CMP)/test.img

WM4_OFF = $(WM4DIR)/offline
.PHONY: wm4-offline test-wm4-offline
wm4-offline: wm4-tools
	$(WM4DIR)/wmcompress bank
	$(PILLM) wm4-fixture
	clang $(WM4_CMP_FLAGS) -DWM4_SD -fstack-usage -c infer.c -o $(WM4_OFF)/infer.o
	clang $(ARM) -DTEN -DHUNDRED -DWM4 -DWM4_COMPARE -DWM4_FILE='"$(WM4DIR)/Q4-row.wm4"' -c start.S -o $(WM4_OFF)/start.o
	clang $(ARM) -DTEN -DHUNDRED -c cache.S -o $(WM4_OFF)/cache.o
	$(LD_LLD) --defsym=hundred_image=1 -T link.ld $(WM4_OFF)/start.o $(WM4_OFF)/cache.o $(WM4_OFF)/infer.o -o $(WM4_OFF)/kernel.elf
	llvm-objcopy -O binary $(WM4_OFF)/kernel.elf $(WM4_OFF)/kernel.img
test-wm4-offline: wm4-offline
	WM4_OFFLINE=1 go test -buildvcs=false -timeout=8m -count=1 -v -run '^TestWM4OfflineSD$$' ./cmd/pillm

PAIR_EVAL ?= ja/hundred/validation.u16
score-original score-merged score-fold: $(PAIR_EVAL)
build/hundred/pair.u16: build/hundred/dataset.json $(PILLM)
	$(PILLM) pair-data > $@.tmp && mv $@.tmp $@

.PHONY: test-go
test-go:
	CGO_ENABLED=0 go test -buildvcs=false ./...

.PHONY: prepare prepare-books verify-prepare
prepare: cli
	$(PILLM) prepare exercises
	$(PILLM) prepare corpus

prepare-books: cli
	$(PILLM) prepare books

# Offline integration check with the historical book and FP32 caches.
verify-prepare: prepare-books
	$(PILLM) prepare exercises
	$(PILLM) prepare remap
	$(PILLM) prepare fold
	$(PILLM) prepare widen
	$(PILLM) prepare check-widen
	set -e; for m in wm ten hundred merged; do \
		$(PILLM) prepare quantize $$m; \
		$(PILLM) prepare reference $$m; \
		cmp build/prepare/$$m/weights.bin ja/$$m/weights.bin; \
		cmp build/prepare/$$m/reference.h ja/$$m/reference.h; \
	done
	set -e; for m in wm ten hundred; do \
		cmp build/prepare/$$m/validation.u16 ja/$$m/validation.u16; \
	done

.PHONY: report
report: cli
	$(PILLM) report

.PHONY: cli-metal
cli-metal:
	mkdir -p build
	CGO_ENABLED=1 go build -tags metal -buildvcs=false -o build/pillm-metal ./cmd/pillm

# Pixel A uses the large-image memory map and USB timing of the 10M build.
PIXEL_A_MODEL ?= build/train/pixel-cool-42/best/A-42
PIXEL_W2_MODEL ?= build/more-prose/New-42
PIXEL_W2_RECALL ?= build/recall-weight/New-42-weights.json
PIXEL_RECALL_WEIGHTS ?=
PIXEL_TEMP ?= 0.8
PIXEL_K ?= 20
PIXEL_LOCAL ?= 1
PIXEL_WINDOW ?= 16
PIXEL_OVERLAP ?= 8
PIXEL_SUFFIX ?= 1
PIXEL_GUARD ?= 0
PIXEL_MIN_P ?= 0
PIXEL_PROMPT_CACHE ?= 0
PIXEL_QPU ?= 0
PIXEL_BOOST ?= 0
PIXEL_CLOCKS ?= $(PIXEL_BOOST)
PIXEL_PENALTY ?= 1
PIXEL_SEED ?= 42
PIXEL_A_FLAGS = $(ARM) -DPIXEL_A -DWHITEMATTER -DARM_FAST -DTEN -O3 -ffreestanding -fno-math-errno -Wall -Wextra
PIXEL_A_FLAGS += -DPIXEL_TEMP=$(PIXEL_TEMP) -DPIXEL_K=$(PIXEL_K) -DPIXEL_PENALTY=$(PIXEL_PENALTY) -DPIXEL_SEED=$(PIXEL_SEED)
PIXEL_A_FLAGS += -DPIXEL_LOCAL=$(PIXEL_LOCAL) -DPIXEL_SUFFIX=$(PIXEL_SUFFIX)
PIXEL_A_FLAGS += -DPIXEL_GUARD=$(PIXEL_GUARD) -DPIXEL_MIN_P=$(PIXEL_MIN_P)
PIXEL_A_FLAGS += -DPIXEL_PROMPT_CACHE=$(PIXEL_PROMPT_CACHE) -DPIXEL_QPU=$(PIXEL_QPU)
PIXEL_A_FLAGS += -DPIXEL_CLOCKS=$(PIXEL_CLOCKS) -DPIXEL_BOOST=$(PIXEL_BOOST)
PIXEL_A_FLAGS += -DPIXEL_WINDOW=$(PIXEL_WINDOW) -DPIXEL_OVERLAP=$(PIXEL_OVERLAP)
PIXEL_TABLES = pixel-a
ifneq ($(strip $(PIXEL_RECALL_WEIGHTS)),)
PIXEL_TABLES = pixel-w2
PIXEL_LAYOUT = -DPIXEL_W2=1
PIXEL_A_FLAGS += $(PIXEL_LAYOUT)
PIXEL_ADAPTER = --recall-weights "$(PIXEL_RECALL_WEIGHTS)"
PIXEL_RAM = --defsym=pixel_w2_image=1
endif
PIXEL_A_LINK = $(LD_LLD) --defsym=large_image=1 $(PIXEL_RAM) -T link.ld build/pixel-a/start.o build/pixel-a/cache.o
.PHONY: pixel-w2 test-pixel-w2
pixel-w2 test-pixel-w2:
	$(MAKE) $(@:pixel-w2=pixel-a) PIXEL_QPU=1 PIXEL_A_MODEL="$(PIXEL_W2_MODEL)" PIXEL_RECALL_WEIGHTS="$(PIXEL_W2_RECALL)"

.PHONY: pixel-a test-pixel-a
pixel-a: cli
	mkdir -p build/pixel-a
	$(PILLM) prepare pixel-a "$(PIXEL_A_MODEL)" $(PIXEL_ADAPTER)
	$(PILLM) tables $(PIXEL_TABLES) > build/pixel-a/tables.h
	clang $(PIXEL_A_FLAGS) -c infer.c -o build/pixel-a/infer.o
	clang $(ARM) -DPIXEL_A -DPIXEL_QPU=$(PIXEL_QPU) -c start.S -o build/pixel-a/start.o
	clang $(ARM) -DTEN $(PIXEL_LAYOUT) -c cache.S -o build/pixel-a/cache.o
	$(PIXEL_A_LINK) build/pixel-a/infer.o -o build/pixel-a/kernel.elf
	llvm-objcopy -O binary build/pixel-a/kernel.elf build/pixel-a/kernel.img
	cp config.txt build/pixel-a/config.txt
ifeq ($(PIXEL_BOOST),1)
	printf 'initial_turbo=0\n' >> build/pixel-a/config.txt
endif

test-pixel-a: pixel-a
	$(PILLM) qemu build/pixel-a/kernel.img "吾輩は猫である。"
	$(PILLM) fixture pixel-a
	clang $(PIXEL_A_FLAGS) -c test_prompt.c -o build/pixel-a/custom.o
	$(PIXEL_A_LINK) build/pixel-a/custom.o -o build/pixel-a/custom.elf
	llvm-objcopy -O binary build/pixel-a/custom.elf build/pixel-a/custom.img
	$(PILLM) qemu build/pixel-a/custom.img "雨の降る夜"
ifneq ($(strip $(PIXEL_RECALL_WEIGHTS)),)
	PIXEL_W2_TEST=1 go test -count=1 -buildvcs=false -timeout 12m ./cmd/pillm -v -run '^TestW2Sequence$$'
endif

ifeq ($(PIXEL_BOOST),1)
test-pixel-a: test-pixel-boost
endif
.PHONY: test-pixel-boost
test-pixel-boost:
	mkdir -p build/pixel-a
	$(CC) -std=c11 -Wall -Wextra -Werror qpu/test_boost.c -o build/pixel-a/test_boost
	build/pixel-a/test_boost

.PHONY: test-pixel-sequence pixel-sequence-image
test-pixel-sequence: pixel-a
	PIXEL_SEQUENCE=1 go test -count=1 -buildvcs=false -timeout 15m ./cmd/pillm -v -run '^TestPixelSequence$$'

pixel-sequence-image:
	clang $(PIXEL_A_FLAGS) -DPIXEL_SEQUENCE -c test_prompt.c -o build/pixel-a/sequence.o
	$(PIXEL_A_LINK) build/pixel-a/sequence.o -o build/pixel-a/sequence.elf
	llvm-objcopy -O binary build/pixel-a/sequence.elf build/pixel-a/sequence.img

include ja/sarashina/Makefile

include ja/sarashina/qwen.mk

include nuc/Makefile
