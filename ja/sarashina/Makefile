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
sarashina-usb-kernel: $(SZ)/assets/index.rs
	mkdir -p $(SU)/boot
	SARA_ASSETS="$(abspath $(SZ))/assets" RUSTFLAGS="-C target-cpu=arm1176jzf-s" cargo +$(SZ_TOOLCHAIN) build --locked --features $(SU_FEATURES) \
	  -Zbuild-std=core -Zbuild-std-features=compiler-builtins-mem --target $(SZ_TARGET) \
	  --manifest-path $(SZ_SRC)/Cargo.toml --release --target-dir $(SU)/target
	clang $(ARM) -DSARASHINA -c start.S -o $(SU)/start.o
	clang $(ARM) -DSARASHINA -c cache.S -o $(SU)/cache.o
	clang $(ARM) $(SU_HAL_FLAGS) -O3 -ffreestanding -Wall -Wextra -Werror -Wno-unused-function -c $(SZ_SRC)/hal.c -o $(SU)/hal.o
ifeq ($(SARA_QPU),1)
	clang $(ARM) -c $(SZ_SRC)/rans.S -o $(SU)/rans.o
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
