# Qwen uses the same ARM USB boot protocol and VideoCore IV direct kernels.
QW := build/qwen
QW_SRC := build/asm-comparison/qwen-0.5b
QW_FLAGS := -DSARASHINA -DSARA_DEV -DQWEN
QW_FOLD ?= 0
# QW_FOLD selects the historical Y1 schedule unless features are explicit.
QW_FEATURES ?= $(if $(filter 1,$(QW_FOLD)),qwen-shared,qwen-fast)
ifneq ($(findstring qwen-fast,$(QW_FEATURES)),)
QW_FLAGS += -DQWEN_FAST
endif
ifneq ($(findstring qwen-counters,$(QW_FEATURES)),)
QW_FLAGS += -DSARA_STRIDE_PROBE
endif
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
	$< -variant C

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
