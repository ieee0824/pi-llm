# Separate artifacts so an experiment never replaces build/boot/kernel.img.
SZ := build/sarashina/zero
SZ_SRC := ja/sarashina
SZ_MIX := experiments/2026-12-22-sarashina-mixed
SZ_BASE := experiments/2026-12-22-sarashina-fmatrix
SZ_TARGET := armv6-none-eabihf
SZ_TOOLCHAIN ?= nightly-2026-02-12
SZ_ADDR := 0x05000000
SZ_MODEL := build/sarashina/mixed/iso-direct-vocab.sfm
SZ_ASSETS := build/sarashina/0.5b
SZ_PROMPT ?= 日本の首都はどこですか。
SZ_LIMIT ?= 6
export SZ_PROMPT
FMATRIX_DIR ?= ../fmatrix

.PHONY: sarashina-zero sarashina-zero-kernel sarashina-zero-check sarashina-zero-run sarashina-zero-test

$(SZ)/mix: $(SZ_MIX)/build.sh $(wildcard $(SZ_MIX)/src/*.go $(SZ_BASE)/src/*.go $(SZ_SRC)/host/*.go)
	bash $(SZ_MIX)/build.sh "$(FMATRIX_DIR)" zero

# index.rs is written last. Repair an incomplete output directory, too.
SZ_GENERATED := $(addprefix $(SZ)/assets/,model.addr names.bin offsets.bin hashes.bin scores.bin rope.bin) $(SZ)/boot/model.sfm
ifneq ($(filter-out $(wildcard $(SZ_GENERATED)),$(SZ_GENERATED)),)
.PHONY: sarashina-zero-repack
$(SZ)/assets/index.rs: sarashina-zero-repack
endif
$(SZ)/assets/index.rs: $(SZ)/mix $(SZ_MODEL) $(SZ_ASSETS)/config.json $(SZ_ASSETS)/tokenizer.model $(SZ_SRC)/Makefile
	$(SZ)/mix zero-pack $(SZ_ADDR)

sarashina-zero-kernel: $(SZ)/assets/index.rs
	SARA_ASSETS="$(abspath $(SZ))/assets" RUSTFLAGS="-C target-cpu=arm1176jzf-s" cargo +$(SZ_TOOLCHAIN) build --locked \
	  -Zbuild-std=core -Zbuild-std-features=compiler-builtins-mem --target $(SZ_TARGET) \
	  --manifest-path $(SZ_SRC)/Cargo.toml --release --target-dir $(SZ)/target
	clang $(ARM) -DSARASHINA -c start.S -o $(SZ)/start.o
	clang $(ARM) -DSARASHINA -c cache.S -o $(SZ)/cache.o
	$(LD_LLD) --gc-sections --defsym=__model_start=$(SZ_ADDR) -T link.ld -Map=$(SZ)/kernel.map \
	  $(SZ)/start.o $(SZ)/cache.o $(SZ)/target/$(SZ_TARGET)/release/libsarashina_zero.a -o $(SZ)/kernel.elf
	llvm-objcopy -O binary $(SZ)/kernel.elf $(SZ)/boot/kernel.img
	llvm-size $(SZ)/kernel.elf

sarashina-zero: sarashina-zero-kernel
	@for f in bootcode.bin start.elf fixup.dat LICENCE.broadcom; do \
	  test -f build/boot/$$f || { echo "Missing build/boot/$$f (make check)"; exit 1; }; done
	grep ' build/boot/' SHA256SUMS | shasum -a 256 -c -
	cp build/boot/bootcode.bin build/boot/start.elf build/boot/fixup.dat build/boot/LICENCE.broadcom $(SZ)/boot/
	cp $(SZ_ASSETS)/LICENSE $(SZ)/boot/LICENSE.sarashina
	(cat config.txt; echo 'gpu_mem=64'; echo 'initramfs model.sfm $(SZ_ADDR)') > $(SZ)/boot/config.txt
	cmp $(SZ_MODEL) $(SZ)/boot/model.sfm

sarashina-zero-check: sarashina-zero-kernel
	$(SZ)/mix zero-check "$(SZ_LIMIT)" "$$SZ_PROMPT"

sarashina-zero-run: sarashina-zero-kernel
	$(SZ)/mix zero-run "$(SZ_LIMIT)" "$$SZ_PROMPT"

sarashina-zero-test: sarashina-zero-kernel
	SARA_ASSETS="$(abspath $(SZ))/assets" cargo test --locked --manifest-path $(SZ_SRC)/Cargo.toml --target-dir $(SZ)/target
	$(SZ)/mix zero-negative

# Small boot image. The Pi itself reads the separate MODEL.SFM on FAT32.
SU := build/sarashina/usb
SU_FEATURES := usb
SU_HAL_FLAGS :=
SU_EXTRA :=
SU_ASSETS := $(SZ)/assets
SU_START_FLAGS :=
SU_ASM_FLAGS :=
DEV_MODEL ?= $(SZ_MODEL)
ifeq ($(SARA_QPU),1)
SU := build/sarashina/qpu
SU_FEATURES := qpu
SU_HAL_FLAGS := -DSARA_QPU
SU_EXTRA := $(SU)/rans.o
endif
ifeq ($(SARA_RECORD),1)
SU := build/sarashina/qpu-sd
SU_FEATURES := record
SU_HAL_FLAGS := -DSARA_QPU -DSARA_RECORD
SU_EXTRA := $(SU)/rans.o
endif
# Both the top-level QEMU test and the recursive ARM build must see
# the same variant. Use the verified 12-job path with paired query heads.
SU_QUAD_VARIANTS = $(SARA_QUAD_Q4) $(SARA_SCALE_WORDS) $(SARA_SCALE_PLD)
SU_PAIR_VARIANTS = $(SARA_PAIR_Q4) $(SARA_WORKERS_10) $(SARA_WORKERS_12) $(SARA_GQA) $(SARA_KV_HEADS) $(SARA_TMU_AHEAD) $(SU_QUAD_VARIANTS)
SU_LUT_VARIANTS = $(SARA_SCALE_LUT) $(SARA_DUAL_LUT) $(SU_PAIR_VARIANTS)
SU_DIRECT_VARIANTS = $(SARA_DIRECT) $(SARA_DUAL_Q4) $(SARA_ROW_INDEX) $(SARA_SCALE_AHEAD) $(SU_LUT_VARIANTS)
SU_DEV_VARIANTS = $(SARA_DEV_V1) $(SARA_DEV_V2) $(SARA_PITCH) $(SARA_EAGER) $(SARA_RANS_PROBE) $(SARA_STRIDE_PROBE) $(SARA_PREPACK) $(SU_DIRECT_VARIANTS)
ifeq ($(filter 1,$(SU_DEV_VARIANTS)),)
SARA_SCALE_WORDS := 1
endif
ifeq ($(SARA_SCALE_WORDS),1)
SARA_SD_BURST ?= 8
SARA_ATTN_TILE ?= 4
SARA_GATE ?= 4
SARA_QUAD_MIN ?= 9
ifneq ($(SARA_PACK_TWO),1)
SARA_PACK_LANES ?= 1
endif
ifneq ($(SARA_SCALE_CRITICAL),1)
SARA_SCALE_CACHE ?= 1
ifeq ($(SARA_SCALE_CACHE),1)
ifneq ($(SARA_BANKS_CRITICAL),1)
SARA_SCALE_BANKS ?= 1
endif
endif
endif
endif
ifneq ($(filter 1,$(SU_QUAD_VARIANTS)),)
SARA_PREFIX ?= 1
ifneq ($(SARA_COLLECT),1)
SARA_COLLECT_WORDS ?= 1
endif
ifneq ($(SARA_UNPACK4),1)
SARA_UNPACK_PLD ?= 1
endif
endif
ifneq ($(abspath $(DEV_MODEL)),$(abspath $(SZ_MODEL)))
ifneq ($(filter 1,$(SU_LUT_VARIANTS)),)
SARA_SCALE_BITS ?= 1
endif
endif
ifeq ($(SARA_DEV),1)
SU := build/sarashina/dev
ifeq ($(SARA_KV2048),1)
ifneq ($(SARA_SCALE_WORDS)$(SARA_PREFIX),11)
$(error SARA_KV2048 requires Y with prefix-cache)
endif
SU := build/sarashina/dev-kv2048
endif
SU_ASSETS := $(SU)/assets
ifeq ($(SARA_KV_PROBE),1)
SU := build/sarashina/y-bottleneck
endif
ifeq ($(SARA_KV_FORMAT),1)
SU := build/sarashina/y-bottleneck/format
endif
ifeq ($(SARA_KV_FAST),1)
SU := build/sarashina/k8v7-fast/run
endif
ifeq ($(SARA_KV_VFP),1)
SU := build/sarashina/k8v7-fast/pi
SARA_INPUT_REUSE ?= 2
# Only the Pi fast image runs the QPU. Hide SiLU behind the first
# up_proj tile. Keep explicit schedule overrides and other builds intact.
ifeq ($(SARA_GATE),4)
SARA_GATE_SCHEDULE ?= 2
endif
endif
ifeq ($(SARA_KV_FAST_BENCH),1)
SU := build/sarashina/k8v7-fast/bench
endif
SU_HAL_FLAGS := -DSARA_QPU -DSARA_DEV
SU_START_FLAGS := -DSARA_DEV
SU_EXTRA := $(SU)/rans.o
ifneq ($(word 2,$(filter 1,$(SU_DEV_VARIANTS))),)
$(error Select only one Sarashina developer variant)
endif
ifeq ($(SARA_SCALE_BITS),1)
ifeq ($(filter 1,$(SU_LUT_VARIANTS)),)
$(error SARA_SCALE_BITS requires an N or later direct variant)
endif
endif
ifeq ($(SARA_DEV_V1),1)
SU_FEATURES := dev
else ifeq ($(SARA_DEV_V2),1)
SU_FEATURES := dev-fast
else
SU_HAL_FLAGS += -DSARA_PITCH
ifeq ($(SARA_RANS_PROBE),1)
SU_FEATURES := rans-probe
SU_ASM_FLAGS := -DSARA_RANS_PROBE -DSARA_DUAL_RANS
else ifeq ($(SARA_STRIDE_PROBE),1)
SU_FEATURES := stride-probe
SU_HAL_FLAGS += -DSARA_STRIDE_PROBE
else ifeq ($(SARA_PITCH),1)
SU_FEATURES := pitch
else
SU_FEATURES := eager
SU_ASM_FLAGS := -DSARA_EAGER
ifneq ($(filter 1,$(SARA_PREPACK) $(SU_DIRECT_VARIANTS)),)
SU_FEATURES := prepack
SU_START_FLAGS += -DSARA_PREPACK
SU_ASM_FLAGS += -DSARA_PREPACK
SU_HAL_FLAGS += -DSARA_PREPACK
ifneq ($(filter 1,$(SU_DIRECT_VARIANTS)),)
SU_FEATURES := direct
ifneq ($(filter 1,$(SU_PAIR_VARIANTS)),)
SU_FEATURES := pair-q4
ifeq ($(SARA_WORKERS_10),1)
SU_FEATURES := workers-10
else ifeq ($(SARA_WORKERS_12),1)
SU_FEATURES := workers-12
else ifeq ($(SARA_GQA),1)
SU_FEATURES := gqa
else ifeq ($(SARA_KV_HEADS),1)
SU_FEATURES := kv-heads
else ifeq ($(SARA_TMU_AHEAD),1)
SU_FEATURES := tmu-ahead
SU_HAL_FLAGS += -DSARA_TMU_AHEAD
else ifneq ($(filter 1,$(SU_QUAD_VARIANTS)),)
SU_FEATURES := quad-q4
ifneq ($(filter 1,$(SARA_SCALE_WORDS) $(SARA_SCALE_PLD)),)
SU_FEATURES := scale-words
SU_ASM_FLAGS += -DSARA_SCALE_WORDS
ifeq ($(SARA_SCALE_PLD),1)
SU_FEATURES := scale-pld
SU_ASM_FLAGS += -DSARA_SCALE_PLD
endif
endif
SU_HAL_FLAGS += -DSARA_TMU_AHEAD -DSARA_QUAD_Q4
ifneq ($(filter 5 9 17,$(SARA_QUAD_MIN)),)
SU_HAL_FLAGS += -DSARA_QUAD_MIN=$(SARA_QUAD_MIN)
else ifneq ($(strip $(SARA_QUAD_MIN)),)
$(error SARA_QUAD_MIN must be 5, 9 or 17)
endif
ifeq ($(SARA_GATE),1)
SU_FEATURES := $(SU_FEATURES),gate-clock
else ifeq ($(SARA_GATE),2)
SU_FEATURES := $(SU_FEATURES),gate-2
else ifeq ($(SARA_GATE),4)
SU_FEATURES := $(SU_FEATURES),gate-4
else ifneq ($(filter-out 0,$(SARA_GATE)),)
$(error SARA_GATE must be 0, 1, 2 or 4)
endif
ifneq ($(filter 1 2,$(SARA_GATE_SCHEDULE)),)
ifneq ($(SARA_SCALE_WORDS)$(SARA_GATE),14)
$(error SARA_GATE_SCHEDULE needs Y with SARA_GATE=4)
endif
ifeq ($(SARA_GATE_SCHEDULE),2)
SU_FEATURES := $(SU_FEATURES),gate-overlap
else
SU_FEATURES := $(SU_FEATURES),gate-split
endif
else ifneq ($(filter-out 0,$(SARA_GATE_SCHEDULE)),)
$(error SARA_GATE_SCHEDULE must be 0, 1 or 2)
endif
ifneq ($(filter 1 2,$(SARA_INPUT_REUSE)),)
ifneq ($(SARA_SCALE_WORDS),1)
$(error SARA_INPUT_REUSE needs the Y layout)
endif
SU_HAL_FLAGS += -DSARA_INPUT_REUSE
ifeq ($(SARA_INPUT_REUSE),2)
SU_FEATURES := $(SU_FEATURES),input-groups
else
SU_FEATURES := $(SU_FEATURES),input-reuse
endif
else ifneq ($(filter-out 0,$(SARA_INPUT_REUSE)),)
$(error SARA_INPUT_REUSE must be 0, 1 or 2)
endif
ifeq ($(SARA_ATTN_TILE),1)
SU_FEATURES := $(SU_FEATURES),attn-clock
else ifeq ($(SARA_ATTN_TILE),2)
SU_FEATURES := $(SU_FEATURES),attn-2
else ifeq ($(SARA_ATTN_TILE),4)
SU_FEATURES := $(SU_FEATURES),attn-4
else ifneq ($(filter-out 0,$(SARA_ATTN_TILE)),)
$(error SARA_ATTN_TILE must be 0, 1, 2 or 4)
endif
ifneq ($(filter 2 4,$(SARA_VALUE_COLS)),)
ifneq ($(SARA_ATTN_TILE),4)
$(error SARA_VALUE_COLS requires SARA_ATTN_TILE=4)
endif
SU_FEATURES := $(SU_FEATURES),value-$(SARA_VALUE_COLS)
else ifneq ($(filter-out 1,$(SARA_VALUE_COLS)),)
$(error SARA_VALUE_COLS must be 1, 2 or 4)
endif
ifeq ($(SARA_HISTORY),2)
SU_FEATURES := $(SU_FEATURES),kv-heads
else ifeq ($(SARA_HISTORY),4)
ifneq ($(SARA_ATTN_TILE),4)
$(error SARA_HISTORY=4 needs SARA_ATTN_TILE=4)
endif
SU_FEATURES := $(SU_FEATURES),kv-stripe
else ifneq ($(filter-out 1,$(SARA_HISTORY)),)
$(error SARA_HISTORY must be 1, 2 or 4)
endif
ifeq ($(SARA_FOLD_TMU),1)
SU_HAL_FLAGS += -DSARA_FOLD_TMU
else ifeq ($(SARA_FILL_BRANCH),1)
SU_HAL_FLAGS += -DSARA_FILL_BRANCH
endif
endif
SU_HAL_FLAGS += -DSARA_DUAL_Q4 -DSARA_PAIR_Q4
else ifeq ($(SARA_DUAL_LUT),1)
SU_FEATURES := dual-lut
SU_HAL_FLAGS += -DSARA_DUAL_Q4
else ifeq ($(SARA_SCALE_LUT),1)
SU_FEATURES := scale-lut
else ifeq ($(SARA_SCALE_AHEAD),1)
SU_FEATURES := scale-ahead
else ifeq ($(SARA_ROW_INDEX),1)
SU_FEATURES := row-index
else ifeq ($(SARA_DUAL_Q4),1)
SU_FEATURES := dual-q4
SU_HAL_FLAGS += -DSARA_DUAL_Q4
endif
ifeq ($(SARA_PREFIX),1)
ifeq ($(filter 1,$(SU_LUT_VARIANTS)),)
$(error SARA_PREFIX requires N or a later direct variant)
endif
SU_FEATURES := $(SU_FEATURES),prefix-cache
endif
ifeq ($(SARA_SCALE_BITS),1)
SU_FEATURES := $(SU_FEATURES),scale-bits
SU_START_FLAGS += -DSARA_SCALE_BITS
endif
ifneq ($(filter 1,$(SARA_PACK_LANES) $(SARA_PACK_TWO)),)
SU_ASM_FLAGS += -DSARA_PACK_LANES
ifeq ($(SARA_PACK_TWO),1)
SU_FEATURES := $(SU_FEATURES),pack-two
SU_ASM_FLAGS += -DSARA_PACK_TWO
else
SU_FEATURES := $(SU_FEATURES),pack-lanes
endif
endif
ifneq ($(filter 1,$(SARA_UNPACK4) $(SARA_UNPACK_PLD)),)
SU_FEATURES := $(SU_FEATURES),unpack-4
SU_ASM_FLAGS += -DSARA_UNPACK4
ifeq ($(SARA_UNPACK_PLD),1)
SU_ASM_FLAGS += -DSARA_UNPACK_PLD
endif
endif
ifeq ($(SARA_COLLECT_WORDS),1)
SU_FEATURES := $(SU_FEATURES),collect-words
SU_ASM_FLAGS += -DSARA_COLLECT_WORDS
else ifeq ($(SARA_COLLECT),1)
SU_FEATURES := $(SU_FEATURES),collect
endif
ifneq ($(filter 1,$(SARA_SCALE_CACHE) $(SARA_SCALE_CRITICAL) $(SARA_SCALE_BANKS) $(SARA_BANKS_CRITICAL)),)
ifneq ($(SARA_SCALE_WORDS),1)
$(error SARA_SCALE_CACHE requires SARA_SCALE_WORDS=1)
endif
ifeq ($(SARA_SCALE_CRITICAL),1)
SU_FEATURES := $(SU_FEATURES),scale-critical
else
SU_FEATURES := $(SU_FEATURES),scale-cache
endif
ifeq ($(SARA_BANKS_CRITICAL),1)
SU_FEATURES := $(SU_FEATURES),scale-banks-critical
else ifeq ($(SARA_SCALE_BANKS),1)
SU_FEATURES := $(SU_FEATURES),scale-banks
endif
endif
SU_START_FLAGS += -DSARA_DIRECT
SU_HAL_FLAGS += -DSARA_DIRECT
endif
endif
endif
endif
endif
ifeq ($(SARA_DEV),1)
ifeq ($(SARA_DEV_V1),1)
ifneq ($(filter 4 8,$(SARA_SD_BURST)),)
$(error SARA_SD_BURST needs dev-fast or later)
endif
endif
ifeq ($(SARA_SD_BURST),8)
SU_FEATURES := $(SU_FEATURES),sd-8
else ifeq ($(SARA_SD_BURST),4)
SU_FEATURES := $(SU_FEATURES),sd-4
else ifneq ($(filter-out 1,$(SARA_SD_BURST)),)
$(error SARA_SD_BURST must be 1, 4 or 8)
endif
ifeq ($(filter 1,$(SARA_DEV_V1) $(SARA_DEV_V2)),)
SARA_VERIFY_PLD ?= 1
SARA_EP0 ?= 1
endif
ifeq ($(SARA_EP0),1)
SU_HAL_FLAGS += -DSARA_EP0
endif
ifeq ($(SARA_SCALE_WORDS),1)
ifeq ($(SARA_VERIFY_PLD),1)
ifneq ($(SARA_VERIFY_8),1)
SARA_CRC_ARM ?= 2
endif
endif
endif
ifneq ($(filter 1 2,$(SARA_CRC_ARM)),)
ifneq ($(SARA_VERIFY_PLD),1)
$(error SARA_CRC_ARM needs SARA_VERIFY_PLD=1)
endif
ifeq ($(SARA_VERIFY_8),1)
$(error SARA_CRC_ARM uses four tables, not eight)
endif
SU_FEATURES := $(SU_FEATURES),verify-arm
SU_ASM_FLAGS += -DSARA_CRC_ARM=$(SARA_CRC_ARM)
else ifneq ($(filter-out 0,$(SARA_CRC_ARM)),)
$(error SARA_CRC_ARM must be 0, 1 or 2)
endif
ifneq ($(filter 1,$(SARA_VERIFY_8) $(SARA_VERIFY_PLD)),)
ifeq ($(SARA_DEV_V1),1)
$(error SARA_VERIFY_8 and SARA_VERIFY_PLD need dev-fast or later)
endif
ifeq ($(SARA_VERIFY_8),1)
SU_FEATURES := $(SU_FEATURES),verify-8
endif
ifeq ($(SARA_VERIFY_PLD),1)
SU_FEATURES := $(SU_FEATURES),verify-pld
endif
endif
endif
ifeq ($(SARA_KV2048),1)
ifneq ($(SARA_QPU)$(SARA_DEV),11)
$(error Use sarashina-dev-kv2048 for the USB K8V7 image)
endif
SU_FEATURES := $(SU_FEATURES),kv-k8v7
ifneq ($(word 2,$(filter 1,$(SARA_KV_PROBE) $(SARA_KV_FORMAT) $(SARA_KV_FAST) $(SARA_KV_VFP) $(SARA_KV_FAST_BENCH))),)
$(error Select one K8V7 kernel at a time)
endif
ifeq ($(SARA_KV_FAST),1)
SU_FEATURES := $(SU_FEATURES),kv-fast
endif
ifeq ($(SARA_KV_VFP),1)
SU_FEATURES := $(SU_FEATURES),kv-vfp
endif
ifeq ($(SARA_KV_FAST_BENCH),1)
SU_FEATURES := $(SU_FEATURES),kv-fast-bench
endif
ifeq ($(SARA_KV_PROBE),1)
SU_FEATURES := $(SU_FEATURES),kv-probe
endif
ifeq ($(SARA_KV_FORMAT),1)
SU_FEATURES := $(SU_FEATURES),kv-format-probe
endif
endif
.PHONY: test-sarashina-ep0
test-sarashina-ep0:
	SARA_EP0_TEST=1 LD_LLD="$(LD_LLD)" go test -buildvcs=false -count=1 -v ./cmd/pillm -run '^TestDevEP0QEMU$$'

.PHONY: test-sarashina-sim test-sarashina-sim-boot test-sarashina-sim-prompts test-sarashina-sim-pty
# These use only local snapshots of the default dev build. No USB or SD.
test-sarashina-sim: cli sarashina-dev
	SARA_DEV_SIM_TEST=1 go test -buildvcs=false -count=1 -timeout 15m -v ./cmd/pillm -run '^TestDevSim(Options|Entry|Flags|SnapshotChanged|QEMU|ProcessExit)$$'

test-sarashina-sim-boot: cli sarashina-dev
	SARA_SIM_BOOT_TEST=1 go test -buildvcs=false -count=1 -timeout 30m -v ./cmd/pillm -run '^TestDevSim(TotalBootTimes|CorruptPackedBank)$$'

test-sarashina-sim-prompts: cli sarashina-dev
	SARA_SIM_PROMPT_TEST=1 go test -buildvcs=false -count=1 -timeout 30m -v ./cmd/pillm -run '^TestDevSimPromptParity$$'

# Exercise the first RAM update after a power cycle on a virtual FAT32 card.
# Rebuild a v1-compatible receiver locally unless testing an archived image.
SARA_COLD_KERNEL ?= build/sarashina/dev-cold/boot/kernel.img
.PHONY: test-sarashina-sim-cold
test-sarashina-sim-cold: cli sarashina-dev
ifeq ($(origin SARA_COLD_KERNEL),file)
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_DEV_V1=1 SU=build/sarashina/dev-cold SU_ASSETS=build/sarashina/dev/assets sarashina-usb-kernel
endif
	SARA_DEV_TEST=1 SARA_DEV_TEST_IMAGE="$(SARA_COLD_KERNEL)" SARA_DEV_TEST_COLD_CHAT=1 \
	  go test -buildvcs=false -count=1 -timeout 15m -v ./cmd/pillm -run '^TestDevQEMU$$'

# Build a second compatible kernel in its own tree. Keep the regular build
# intact. The pseudo-terminal is the *only* port this test can open.
test-sarashina-sim-pty: cli sarashina-dev
	@test "$$(go env GOOS)" = darwin || { echo 'This test needs the macOS serial adapter.'; exit 1; }
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_EP0=0 SU=build/sarashina/dev-pty SU_ASSETS=build/sarashina/dev/assets sarashina-usb-kernel
	SARA_DEV_TEST_PTY=1 SARA_DEV_TEST_PTY_LOOPS=1 SARA_DEV_SIM_PREVIOUS=build/sarashina/dev-pty/boot/kernel.img \
	  go test -race -buildvcs=false -count=1 -timeout 15m -v ./cmd/pillm -run '^TestDevPTYQEMU$$'

.PHONY: test-sarashina-input
test-sarashina-input:
	SARA_INPUT_TEST=1 LD_LLD="$(LD_LLD)" go test -buildvcs=false -count=1 -v ./cmd/pillm -run '^TestDevInputQEMU$$'

.PHONY: sarashina-dev sarashina-dev-chat sarashina-dev-sim sarashina-dev-plan sarashina-dev-run sarashina-dev-restore test-sarashina-dev
sarashina-dev:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 sarashina-usb-kernel
.PHONY: sarashina-dev-kv2048 test-sarashina-dev-kv2048 test-sarashina-dev-kv2048-board
sarashina-dev-kv2048:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_KV2048=1 sarashina-usb-kernel
.PHONY: sarashina-dev-kv-probe
sarashina-dev-kv-probe:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_KV2048=1 SARA_KV_PROBE=1 sarashina-usb-kernel
.PHONY: sarashina-dev-kv-format
sarashina-dev-kv-format:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_KV2048=1 SARA_KV_FORMAT=1 sarashina-usb-kernel
.PHONY: sarashina-dev-kv-fast sarashina-dev-kv-fast-sim sarashina-dev-kv-fast-pi sarashina-dev-kv-fast-bench
# Both images link the same tokenizer and 2048-row RoPE assets. Build in
# sequence, even under -j, to keep asset generation single-writer.
sarashina-dev-kv-fast:
	$(MAKE) sarashina-dev-kv-fast-sim
	$(MAKE) sarashina-dev-kv-fast-pi
sarashina-dev-kv-fast-sim:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_KV2048=1 SARA_KV_FAST=1 sarashina-usb-kernel
sarashina-dev-kv-fast-pi:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_KV2048=1 SARA_KV_VFP=1 sarashina-usb-kernel
sarashina-dev-kv-fast-bench:
	$(MAKE) SARA_QPU=1 SARA_DEV=1 SARA_KV2048=1 SARA_KV_FAST_BENCH=1 sarashina-usb-kernel
# The emulator drives the same RAM image over PL011. It never opens USB.
test-sarashina-dev-kv2048: sarashina-dev-kv2048
	SARA_KV2048_SIM=1 go test -buildvcs=false -count=1 -v -timeout 8h5m ./cmd/pillm -run '^TestDevKV2048QEMU$$'
# Require an already-running, GPU-verified K8V7 image. No implicit upload.
test-sarashina-dev-kv2048-board:
	SARA_KV2048_BOARD=1 go test -buildvcs=false -count=1 -v -timeout 90m ./cmd/pillm -run '^TestDevKV2048Board$$'
# Only the simulator. This target never probes a connected Pi.
sarashina-dev-sim: cli sarashina-dev
	./build/pillm dev sim $(if $(filter 1,$(SARA_PREPACK) $(SU_DIRECT_VARIANTS)),--prepack) $(if $(filter 1,$(SARA_PREFIX)),--reuse) --length 6
sarashina-dev-chat: cli sarashina-dev
	./build/pillm dev chat --keep-open --ram $(if $(filter 1,$(DEV_DELTA)),--delta)
sarashina-dev-plan: cli sarashina-dev
	./build/pillm dev plan $(if $(filter 1,$(DEV_DELTA)),--delta)
sarashina-dev-run: cli sarashina-dev
	./build/pillm dev run $(if $(filter 1,$(DEV_DELTA)),--delta)
sarashina-dev-restore: cli
	$(MAKE) DEV_MODEL="$(SZ_MODEL)" sarashina-dev
	./build/pillm dev run --sd-model
# The flags correspond to the selected image, not the boot loader's version.
test-sarashina-dev: sarashina-dev
	SARA_DEV_TEST=1 SARA_DEV_TEST_COLD_MODEL="$(DEV_MODEL)" \
	SARA_DEV_TEST_SCALE_WORDS="$(SARA_SCALE_WORDS)" SARA_DEV_TEST_SCALE_PLD="$(SARA_SCALE_PLD)" \
	SARA_DEV_TEST_PREFIX="$(SARA_PREFIX)" SARA_DEV_TEST_PITCH="$(SARA_PITCH)" SARA_DEV_TEST_RANS="$(SARA_RANS_PROBE)" \
	SARA_DEV_TEST_STRIDE="$(SARA_STRIDE_PROBE)" SARA_DEV_TEST_PACKED="$(filter 1,$(SARA_PREPACK) $(SU_DIRECT_VARIANTS))" \
	SARA_DEV_TEST_DIRECT="$(filter 1,$(SU_DIRECT_VARIANTS))" SARA_DEV_TEST_DUAL="$(SARA_DUAL_Q4)" SARA_DEV_TEST_ROWS="$(SARA_ROW_INDEX)" \
	SARA_DEV_TEST_SCALE_AHEAD="$(SARA_SCALE_AHEAD)" SARA_DEV_TEST_SCALE_LUT="$(SARA_SCALE_LUT)" \
	SARA_DEV_TEST_DUAL_LUT="$(SARA_DUAL_LUT)" SARA_DEV_TEST_PAIR_Q4="$(SARA_PAIR_Q4)" \
	SARA_DEV_TEST_WORKERS_10="$(SARA_WORKERS_10)" SARA_DEV_TEST_WORKERS_12="$(SARA_WORKERS_12)" \
	SARA_DEV_TEST_GQA="$(SARA_GQA)" SARA_DEV_TEST_KV_HEADS="$(SARA_KV_HEADS)" SARA_DEV_TEST_TMU_AHEAD="$(SARA_TMU_AHEAD)" SARA_DEV_TEST_QUAD_Q4="$(SARA_QUAD_Q4)" \
	SARA_DEV_TEST_EAGER="$(if $(filter 1,$(SARA_DEV_V1) $(SARA_DEV_V2) $(SARA_PITCH) $(SARA_STRIDE_PROBE)),0,1)" \
	go test -buildvcs=false -count=1 -timeout 100m -v ./cmd/pillm -run '^TestDevQEMU$$'

.PHONY: sarashina-dev-assets
sarashina-dev-assets: $(SZ)/mix
	$(SZ)/mix dev-pack $(if $(filter 1,$(SARA_KV2048)),--kv2048) "$(DEV_MODEL)"
.PHONY: sarashina-qpu-sd test-sarashina-qpu-sd
sarashina-qpu-sd:
	$(MAKE) SARA_QPU=1 SARA_RECORD=1 sarashina-usb

test-sarashina-qpu-sd: sarashina-qpu-sd
	SARA_SD_TEST=1 SARA_QPU_TEST=1 SARA_RECORD_TEST=1 go test -buildvcs=false -count=1 -v -timeout 25m ./cmd/pillm -run '^TestSaraSD$$'

.PHONY: sarashina-qpu test-sarashina-qpu
sarashina-qpu:
	$(MAKE) SARA_QPU=1 sarashina-usb

test-sarashina-qpu: sarashina-qpu
	SARA_SD_TEST=1 SARA_QPU_TEST=1 go test -buildvcs=false -count=1 -v -timeout 25m ./cmd/pillm -run '^TestSaraSD$$'
.PHONY: sarashina-usb-kernel sarashina-usb test-sarashina-usb
sarashina-usb-kernel: $(if $(filter 1,$(SARA_DEV)),sarashina-dev-assets,$(SZ)/assets/index.rs)
	mkdir -p $(SU)/boot
	SARA_ASSETS="$(abspath $(SU_ASSETS))" RUSTFLAGS="-C target-cpu=arm1176jzf-s" cargo +$(SZ_TOOLCHAIN) build --locked --features $(SU_FEATURES) \
	  -Zbuild-std=core -Zbuild-std-features=compiler-builtins-mem --target $(SZ_TARGET) \
	  --manifest-path $(SZ_SRC)/Cargo.toml --release --target-dir $(SU)/target
	clang $(ARM) -DSARASHINA $(SU_START_FLAGS) -c start.S -o $(SU)/start.o
	clang $(ARM) -DSARASHINA $(SU_START_FLAGS) -c cache.S -o $(SU)/cache.o
	clang $(ARM) $(SU_HAL_FLAGS) -O3 -ffreestanding -Wall -Wextra -Werror -Wno-unused-function -c $(SZ_SRC)/hal.c -o $(SU)/hal.o
ifeq ($(SARA_QPU),1)
	clang $(ARM) $(SU_ASM_FLAGS) -c $(SZ_SRC)/rans.S -o $(SU)/rans.o
endif
	$(LD_LLD) --gc-sections --defsym=__model_start=$(SZ_ADDR) -T link.ld -Map=$(SU)/kernel.map \
	  $(SU)/start.o $(SU)/cache.o $(SU)/hal.o $(SU_EXTRA) $(SU)/target/$(SZ_TARGET)/release/libsarashina_zero.a -o $(SU)/kernel.elf
	llvm-objcopy -O binary $(SU)/kernel.elf $(SU)/boot/kernel.img
	llvm-size $(SU)/kernel.elf

sarashina-usb: sarashina-usb-kernel
	grep ' build/boot/' SHA256SUMS | shasum -a 256 -c -
	cp build/boot/bootcode.bin build/boot/start.elf build/boot/fixup.dat build/boot/LICENCE.broadcom $(SU)/boot/
	cp $(SZ_ASSETS)/LICENSE $(SU)/boot/LICENSE.sarashina
	(cat config.txt; echo 'initial_turbo=0') > $(SU)/boot/config.txt
	cp $(SZ_MODEL) $(SU)/boot/model.sfm
	cmp $(SZ_MODEL) $(SU)/boot/model.sfm

test-sarashina-usb: sarashina-usb
	SARA_SD_TEST=1 go test -buildvcs=false -count=1 -v -timeout 25m ./cmd/pillm -run '^TestSaraSD$$'
