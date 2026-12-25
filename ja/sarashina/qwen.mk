# Qwen uses the same ARM USB boot protocol and VideoCore IV direct kernels.
QW := build/qwen
QW_SRC := build/asm-comparison/qwen-0.5b
QW_FLAGS := -DSARASHINA -DSARA_DEV -DQWEN
QW_FOLD ?= 0
QW_BACKOFF ?= 0
QW_ORDER ?= 0
QW_FLAGS += -DQW_ORDER=$(QW_ORDER)
ifeq ($(QW_KEEP_IC),1)
QW_FLAGS += -DQWEN_KEEP_IC
endif
ifeq ($(QW_SHARE_KV),1)
QW_FLAGS += -DQWEN_SHARE_KV
ifeq ($(QW_TRIO),1)
QW_FLAGS += -DQWEN_TRIO
endif
else ifeq ($(QW_TRIO),1)
$(error QW_TRIO=1 requires QW_SHARE_KV=1)
endif
ifneq ($(filter 0 8,$(QW_LAG)),)
QW_FLAGS += -DQWEN_LAG=$(QW_LAG)
endif
QW_PIPE ?= 0
ifeq ($(QW_PIPE),1)
QW_FLAGS += -DQWEN_PIPE
endif
ifneq ($(filter 0 1 2,$(QW_DUO)),)
QW_FLAGS += -DQWEN_DUO=$(QW_DUO) -DQWEN_STREAM
endif
ifeq ($(QW_LOOP),1)
QW_FLAGS += -DQWEN_LOOP
endif
ifeq ($(QW_FLOW),1)
QW_FLAGS += -DQWEN_FLOW -DQWEN_STREAM
endif
ifeq ($(QW_MERGE),1)
QW_FLAGS += -DQWEN_MERGE -DQWEN_STREAM
endif
QW_STREAM ?= 0
ifeq ($(QW_STREAM),4)
QW_FLAGS += -DQWEN_STREAM -DQWEN_FOUR
else ifeq ($(QW_STREAM),1)
QW_FLAGS += -DQWEN_STREAM
endif
QW_BURST ?= 0
ifeq ($(QW_BURST),1)
QW_FLAGS += -DQWEN_BURST
endif
QW_BRANCH ?= 0
QW_FLAGS += -DQW_BACKOFF=$(QW_BACKOFF) -DQW_BRANCH=$(QW_BRANCH)
# QW_FOLD selects the historical Y1 schedule unless features are explicit.
QW_FEATURES ?= $(if $(filter 1,$(QW_FOLD)),qwen-shared,qwen-fast)
# Cargo resolves feature dependencies for Rust. Mirror the ones that
# affect the ARM / QPU ABI here, including Jobs.panel and Jobs.bank.
QW_COMMA := ,
QW_KEYS := $(subst $(QW_COMMA), ,$(QW_FEATURES))
ifneq ($(filter qwen-turn,$(QW_KEYS)),)
QW_KEYS += qwen-online
endif
ifneq ($(filter qwen-recall,$(QW_KEYS)),)
QW_KEYS += qwen-recheck
endif
ifneq ($(filter qwen-recheck,$(QW_KEYS)),)
QW_KEYS += qwen-rescue
endif
ifneq ($(filter qwen-fitted,$(QW_KEYS)),)
QW_KEYS += qwen-map
endif
ifneq ($(filter qwen-route,$(QW_KEYS)),)
QW_KEYS += qwen-guide
endif
ifneq ($(filter qwen-five,$(QW_KEYS)),)
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_FIVE
endif
QW_GUIDES := qwen-map qwen-project qwen-rescue qwen-rank qwen-guide qwen-join qwen-ping qwen-cap256 qwen-cap512 qwen-cap1024 qwen-eager qwen-copy qwen-adjust qwen-mid qwen-mix qwen-hot qwen-screen qwen-guard
QW_HIWIDE := $(QW_GUIDES) qwen-two qwen-online qwen-partial qwen-plane qwen-six qwen-weave qwen-bank qwen-scan
ifneq ($(filter qwen-ping,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PING
endif
ifneq ($(filter qwen-two,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_TWO
endif
ifeq ($(QW_SHARE_KV),1)
ifeq ($(filter qwen-online,$(QW_KEYS)),)
$(error QW_SHARE_KV=1 requires qwen-online or qwen-turn)
endif
ifneq ($(filter qwen-partial,$(QW_KEYS)),)
$(error QW_SHARE_KV=1 does not support qwen-partial)
endif
endif
ifneq ($(filter qwen-partial,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PARTIAL
endif
ifneq ($(filter qwen-online qwen-partial,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_ONLINE
endif
ifneq ($(filter qwen-six,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_SIX -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-map,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_MAP
endif
ifneq ($(filter qwen-map qwen-project qwen-rescue,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_RESCUE
endif
ifneq ($(filter qwen-map qwen-project qwen-rescue qwen-rank,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_RANK -DQWEN_FLOW -DQWEN_STREAM -DQWEN_FOUR
endif
ifneq ($(filter qwen-plane qwen-six qwen-rank qwen-map qwen-project qwen-rescue,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PLANE
endif
ifneq ($(filter qwen-bank,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_BANK
endif
ifneq ($(filter qwen-scan qwen-bank qwen-weave,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_SCAN
endif
ifneq ($(filter qwen-hi $(QW_HIWIDE),$(QW_KEYS)),)
QW_FLAGS += -DQWEN_HI
endif
ifneq ($(filter qwen-center,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_CENTER
endif
ifneq ($(filter qwen-half,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_HALF
endif
ifneq ($(filter qwen-half qwen-wide qwen-wide-head qwen-twin $(QW_HIWIDE),$(QW_KEYS)),)
QW_FLAGS += -DQWEN_WIDE
endif
ifneq ($(filter qwen-fast -DQWEN_HI -DQWEN_CENTER -DQWEN_WIDE,$(QW_KEYS) $(QW_FLAGS)),)
QW_FLAGS += -DQWEN_FAST
endif
ifneq ($(filter qwen-counters qwen-shapes qwen-scan qwen-bank,$(QW_KEYS)),)
QW_FLAGS += -DSARA_STRIDE_PROBE
endif
QW_FLAGS := $(sort $(QW_FLAGS))
QW_HAL := -DSARA_INPUT_REUSE $(if $(filter 1,$(QW_FOLD)),-DSARA_FOLD_TMU) -DSARA_QPU -DSARA_PITCH -DSARA_EP0 -DSARA_DIRECT -DSARA_PAIR_Q4 -DSARA_QUAD_Q4 -DSARA_QUAD_MIN=9 -DSARA_TMU_AHEAD
.PHONY: qwen-zero qwen-test qwen-kernel qwen-compare qwen-refine qwen-fetch
qwen-fetch: build/qwenpack
	$< -variant fetch

build/qwenpack: go.mod go.sum $(filter-out %_test.go,$(wildcard cmd/qwenpack/*.go internal/qwen/*.go))
	mkdir -p build
	go build -buildvcs=false -o $@ ./cmd/qwenpack

qwen-compare: build/qwenpack
	$< -variant compare

qwen-refine: build/qwenpack
	$< -variant refine

$(QW)/assets/index.rs: build/qwenpack $(QW_SRC)/model.safetensors $(QW_SRC)/tokenizer.json
	$< -variant C -out "$(QW)"

QW_ASSETS := $(addprefix $(QW)/assets/,bytes.bin kinds.bin merges.bin offsets.bin rope.bin vocab.bin) $(QW)/boot/model.sfm
ifneq ($(filter-out $(wildcard $(QW_ASSETS)),$(QW_ASSETS)),)
.PHONY: qwen-repair
$(QW)/assets/index.rs: qwen-repair
endif
qwen-kernel: $(QW)/assets/index.rs
	SARA_ASSETS="$(abspath $(QW))/assets" RUSTFLAGS="-C target-cpu=arm1176jzf-s" cargo +$(SZ_TOOLCHAIN) build --locked \
	  -Zbuild-std=core -Zbuild-std-features=compiler-builtins-mem --target $(SZ_TARGET) \
	  --manifest-path $(SZ_SRC)/Cargo.toml --release --features $(QW_FEATURES) --target-dir $(QW)/target
	clang $(ARM) $(QW_FLAGS) -c start.S -o $(QW)/start.o
	clang $(ARM) $(QW_FLAGS) -c cache.S -o $(QW)/cache.o
	clang $(ARM) $(QW_FLAGS) $(QW_HAL) -O3 -ffreestanding -Wall -Wextra -Werror -Wno-unused-function -c $(SZ_SRC)/hal.c -o $(QW)/hal.o
	$(LD_LLD) --gc-sections --defsym=__model_start=$(SZ_ADDR) -T link.ld -Map=$(QW)/kernel.map \
	  $(QW)/start.o $(QW)/cache.o $(QW)/hal.o $(QW)/target/$(SZ_TARGET)/release/libsarashina_zero.a -o $(QW)/kernel.elf
	llvm-objcopy -O binary $(QW)/kernel.elf $(QW)/boot/kernel.img
	llvm-size $(QW)/kernel.elf
	test "$$(wc -c <$(QW)/boot/kernel.img)" -le 8388608

qwen-zero: qwen-kernel $(PILLM)

qwen-test: qwen-zero
	SARA_ASSETS="$(abspath $(QW))/assets" cargo test --locked --features $(QW_FEATURES) --manifest-path $(SZ_SRC)/Cargo.toml --target-dir $(QW)/target
	go test -buildvcs=false ./internal/qwen ./cmd/qwenpack ./cmd/pillm

.PHONY: qwen-sim-test
qwen-sim-test: qwen-zero
	QWEN_SIM_TEST=1 go test -buildvcs=false -timeout 10m -count=1 -v -run '^TestQwenSim$$' ./cmd/pillm

# These are independent RAM-only images. Keep the ordinary kernel and
# model untouched. The trained proposal is used only for greedy decode.
QW_STUDY := experiments/2026-12-25-qwen-10tps
QW_SPEC := qwen-ping,qwen-clock,qwen-adjust,qwen-cap256
QW_COMPUTE := $(QW_SPEC),qwen-online,qwen-plane
QW_TUNE := QW_BRANCH=1 QW_BURST=1
QW_PANEL := $(QW_TUNE) QW_STREAM=4 QW_PIPE=1 QW_FLOW=1
QW_SEARCH := qwen-join,qwen-online,qwen-clock,qwen-plane,qwen-adjust,qwen-rank,qwen-rescue,qwen-map,qwen-fitted,qwen-route,qwen-turn,qwen-recheck,qwen-cap512,qwen-screen,qwen-guard
QW_EXPERIMENTS := qwen-strict qwen-full qwen-speed qwen-search qwen-trio qwen-recall qwen-trio-recall
.PHONY: $(QW_EXPERIMENTS)
qwen-trio: QW_PRESET := QW_FEATURES=$(QW_SEARCH) $(QW_PANEL) QW_SHARE_KV=1 QW_TRIO=1
qwen-recall: QW_PRESET := QW_FEATURES=$(QW_SEARCH),qwen-recall $(QW_PANEL) QW_SHARE_KV=1
qwen-trio-recall: QW_PRESET := QW_FEATURES=$(QW_SEARCH),qwen-recall $(QW_PANEL) QW_SHARE_KV=1 QW_TRIO=1
qwen-search: QW_PRESET := QW_FEATURES=$(QW_SEARCH) $(QW_PANEL) QW_SHARE_KV=1
qwen-speed: QW_PRESET := QW_FEATURES=$(QW_COMPUTE),qwen-guard $(QW_PANEL)
qwen-full: QW_PRESET := QW_FEATURES=$(QW_COMPUTE) $(QW_PANEL)
qwen-strict: QW_PRESET := QW_FEATURES=$(QW_SPEC) $(QW_TUNE)
$(QW_EXPERIMENTS): $(PILLM) $(QW)/assets/index.rs
	bash $(QW_STUDY)/prepare.sh $@
	$(MAKE) qwen-kernel QW=build/$@ $(QW_PRESET)
