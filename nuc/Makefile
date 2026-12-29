# x64 EFI guest. Use the same pinned rust-src toolchain as the Pi build.
NUC_DIR := build/nuc
NUC_ESP ?= $(NUC_DIR)/guest
NUC_TARGET := $(NUC_DIR)/x64-sse2.json
NUC_CARGO = SARA_ASSETS="$(abspath $(QW))/assets" cargo +$(SZ_TOOLCHAIN)

# Rust's stock UEFI target uses soft float, even on x64. Keep its entry point,
# linkage and no-red-zone ABI, but compile everything, including core, for SSE2.
$(NUC_TARGET): nuc/Makefile
	mkdir -p $(NUC_DIR)
	rustc +$(SZ_TOOLCHAIN) -Zunstable-options --target x86_64-unknown-uefi --print target-spec-json > $@.base
	sed -e '/"rustc-abi": "softfloat"/d' -e 's/-mmx,-sse,+soft-float/-mmx,+sse,+sse2/' \
	  -e 's/"singlethread": true/"singlethread": false/' $@.base > $@.tmp
	grep -q '+sse2' $@.tmp
	mv $@.tmp $@

.PHONY: nuc-efi
nuc-efi: $(NUC_TARGET) $(QW)/assets/index.rs
	$(NUC_CARGO) build --locked -Zjson-target-spec -Zbuild-std=core,alloc \
	  -Zbuild-std-features=compiler-builtins-mem --target $(NUC_TARGET) \
	  --manifest-path nuc/Cargo.toml --release --target-dir $(NUC_DIR)/target $(NUC_EFI_FEATURES)
	mkdir -p "$(NUC_ESP)/EFI/BOOT"
	cp $(NUC_DIR)/target/x64-sse2/release/pillm-nuc.efi "$(NUC_ESP)/EFI/BOOT/BOOTX64.EFI"

# Staging trees only. These recipes never mount a volume or open a raw disk.
.PHONY: nuc-lan
nuc-lan: nuc-efi cli
	mkdir -p $(NUC_DIR)/kit/lan/EFI/BOOT
	cp "$(NUC_ESP)/EFI/BOOT/BOOTX64.EFI" $(NUC_DIR)/kit/lan/EFI/BOOT/
	printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > $(NUC_DIR)/kit/lan/nuc.cfg

# A separate, fixed EFI can load one signed RAM app at a time.
# Stage only. The private key is neither a build input nor a USB file.
NUC_LANBOOT_PUBLIC ?= $(HOME)/Library/Application Support/pi-llm/lanboot/public
NUC_LANBOOT_DIR := $(NUC_DIR)/lanboot
NUC_LANBOOT_ESP ?= $(NUC_LANBOOT_DIR)/stage
.PHONY: nuc-lanboot
nuc-lanboot: $(NUC_TARGET)
	test -r "$(NUC_LANBOOT_PUBLIC)"
	PILLM_LAN_PUBKEY="$(NUC_LANBOOT_PUBLIC)" RUSTFLAGS='--cfg curve25519_dalek_backend="serial"' \
	  cargo +$(SZ_TOOLCHAIN) build --locked -j1 -Zjson-target-spec -Zbuild-std=core,alloc \
	  -Zbuild-std-features=compiler-builtins-mem --target $(NUC_TARGET) \
	  --manifest-path nuc/lanboot/Cargo.toml --release --target-dir $(NUC_LANBOOT_DIR)/target
	mkdir -p "$(NUC_LANBOOT_ESP)/EFI/BOOT"
	cp $(NUC_LANBOOT_DIR)/target/x64-sse2/release/pillm-lanboot.efi "$(NUC_LANBOOT_ESP)/EFI/BOOT/BOOTX64.EFI"
	printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$(NUC_LANBOOT_ESP)/nuc.cfg"

# The reset-capable lab is a signed RAM app, not a replacement USB loader.
NUC_RESTART_ESP ?= $(NUC_DIR)/igpu-restart/esp
NUC_RESTART_TARGET ?= $(NUC_DIR)/target
.PHONY: nuc-gpu-restart nuc-gpu-generate nuc-qwen4
nuc-qwen4: NUC_GPU_FEATURE := qwen4
nuc-qwen4: NUC_RESTART_ESP := $(NUC_DIR)/qwen-moe/esp
nuc-gpu-restart: NUC_GPU_FEATURE := native-restart
nuc-gpu-generate: NUC_GPU_FEATURE := native-generate
nuc-gpu-generate: NUC_RESTART_ESP := $(NUC_DIR)/igpu-generate/esp
nuc-gpu-restart nuc-gpu-generate nuc-qwen4: $(NUC_TARGET) $(QW)/assets/index.rs
	test -r "$(NUC_LANBOOT_PUBLIC)"
	PILLM_LAN_PUBKEY="$(NUC_LANBOOT_PUBLIC)" RUSTFLAGS='--cfg curve25519_dalek_backend="serial"' \
	  $(NUC_CARGO) build --locked -j1 -Zjson-target-spec -Zbuild-std=core,alloc \
	  -Zbuild-std-features=compiler-builtins-mem --target $(NUC_TARGET) \
	  --manifest-path nuc/Cargo.toml --release --target-dir "$(NUC_RESTART_TARGET)" --features $(NUC_GPU_FEATURE)
	mkdir -p "$(NUC_RESTART_ESP)/EFI/BOOT"
	cp "$(NUC_RESTART_TARGET)/x64-sse2/release/pillm-nuc.efi" "$(NUC_RESTART_ESP)/EFI/BOOT/BOOTX64.EFI"

# Large weights are optional, and never go onto the USB boot volume.
NUC_CODER15 := $(NUC_DIR)/qwen-1.5b
NUC_SRC15 := build/asm-comparison/qwen-1.5b
.PHONY: nuc-fetch15 nuc-model15 nuc-check15
nuc-fetch15: build/qwenpack
	$< -size 1.5b -variant fetch

nuc-model15: $(NUC_CODER15)/boot/model.sfm

$(NUC_CODER15)/boot/model.sfm: build/qwenpack $(NUC_SRC15)/model.safetensors $(NUC_SRC15)/tokenizer.json
	$< -size 1.5b -variant C

$(NUC_CODER15)/compact.sfm: $(NUC_CODER15)/boot/model.sfm $(PILLM)
	$(PILLM) nuc pack --out "$@.tmp" "$<"
	mv "$@.tmp" "$@"

nuc-check15: nuc-efi $(NUC_CODER15)/compact.sfm
	NUC_CODER15_TEST=$(NUC_CODER15)/compact.sfm go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 65m -run '^TestNucCoder15VM$$' ./cmd/pillm

# Optional 3B research profile. The source is split across two BF16 shards.
NUC_CODER3 := $(NUC_DIR)/qwen-3b
NUC_SRC3 := build/asm-comparison/qwen-3b
.PHONY: nuc-fetch3 nuc-model3
nuc-fetch3: build/qwenpack
	$< -size 3b -variant fetch

nuc-model3: $(NUC_CODER3)/boot/model.sfm

$(NUC_CODER3)/boot/model.sfm: build/qwenpack $(NUC_SRC3)/model.safetensors.index.json \
  $(NUC_SRC3)/model-00001-of-00002.safetensors $(NUC_SRC3)/model-00002-of-00002.safetensors $(NUC_SRC3)/tokenizer.json
	$< -size 3b -variant C

.PHONY: nuc-check3
nuc-check3: nuc-efi $(NUC_CODER3)/boot/model.sfm $(NUC_CODER15)/boot/model.sfm
	NUC_CODER3_TEST=$(if $(strip $(NUC_GUIDE3)),guide,plain) go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 75m -run '^TestNucCoder3VM$$' ./cmd/pillm

.PHONY: nuc-check-pool-panels
nuc-check-pool-panels:
	$(MAKE) nuc-efi NUC_EFI_FEATURES="--features pool-check" NUC_ESP="$(abspath $(NUC_DIR)/pool-test)"
	NUC_ESP="$(abspath $(NUC_DIR)/pool-test)" NUC_POOL_TEST=probe go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 6m -run '^TestNucPoolProbeVM$$' ./cmd/pillm

.PHONY: nuc-check-pool
nuc-check-pool:
	@test -s "$(NUC_GUIDE3)" && test -s "$(NUC_CODER3)/boot/model.sfm" || { echo 'Set NUC_GUIDE3 to the 3B guide and run make nuc-model3 first.' >&2; exit 1; }
	$(MAKE) nuc-efi
	NUC_POOL_TEST=probe go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 6m -run '^TestNucPoolProbeVM$$' ./cmd/pillm
	NUC_POOL_TEST=3b go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 115m -run '^TestNucPool3BVM$$' ./cmd/pillm

# One VM at a time. No weights or hardware interfaces for the short tests.
.PHONY: nuc-check-ports-micro nuc-check-ports
nuc-check-ports-micro: nuc-efi
	NUC_ESP="$(abspath $(NUC_ESP))" NUC_PORT_TEST=smt go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 22m -run '^TestNucContentionVM$$' ./cmd/pillm
	NUC_ESP="$(abspath $(NUC_ESP))" NUC_PORT_TEST=micro go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 95m -run '^TestNucPortMicroVM$$' ./cmd/pillm

nuc-check-ports:
	@test -s "$(NUC_GUIDE3)" && test -s "$(NUC_CODER3)/boot/model.sfm" || { echo 'Set NUC_GUIDE3 and supply the QW41 Coder 3B file first.' >&2; exit 1; }
	$(MAKE) nuc-check-ports-micro
	NUC_ESP="$(abspath $(NUC_ESP))" NUC_PORT_TEST=3b go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 155m -run '^TestNucPort3BVM$$' ./cmd/pillm

.PHONY: nuc-check-exact
nuc-check-exact: nuc-efi $(QW)/boot/model.sfm $(NUC_CODER15)/boot/model.sfm
	NUC_EXACT_VM=fallback go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 45m -run '^TestNucExactVM$$' ./cmd/pillm
	NUC_EXACT_VM=avx2 go test -p 1 -buildvcs=false -count=1 -v -parallel=1 -timeout 45m -run '^TestNucExactVM$$' ./cmd/pillm

.PHONY: nuc-kit
nuc-kit: nuc-efi cli
	mkdir -p $(NUC_DIR)/kit/info/EFI/BOOT $(NUC_DIR)/kit/qwen/EFI/BOOT
	cp "$(NUC_ESP)/EFI/BOOT/BOOTX64.EFI" $(NUC_DIR)/kit/info/EFI/BOOT/
	cp "$(NUC_ESP)/EFI/BOOT/BOOTX64.EFI" $(NUC_DIR)/kit/qwen/EFI/BOOT/
	printf '%s\n' 'info tcp 10.0.2.15 10.0.2.100 24041' > $(NUC_DIR)/kit/info/nuc.cfg
	printf '%s\n' 'tcp 10.0.2.15 10.0.2.100 24041' > $(NUC_DIR)/kit/qwen/nuc.cfg
	cp $(QW)/boot/model.sfm $(NUC_DIR)/kit/qwen/

.PHONY: nuc-test nuc-check nuc-confirm
nuc-test: nuc-kit
	$(NUC_CARGO) test --locked --release --lib --manifest-path nuc/Cargo.toml --target-dir $(NUC_DIR)/target
	NUC_VM_TEST=1 go test -buildvcs=false -count=1 -v -timeout=20m -run '^TestNuc(Wire|Interactive|Options|VM|Inventory|Kit)$$' ./cmd/pillm

nuc-check: nuc-efi build/qwenpack
	NUC_DEV_VERIFY=1 go test -buildvcs=false -count=1 -v -timeout=50m -run '^TestNucDevelopment$$' ./cmd/pillm

nuc-confirm: nuc-efi build/qwenpack
	NUC_CONFIRM=1 go test -buildvcs=false -count=1 -v -timeout=145m -run '^TestNucConfirmation$$' ./cmd/pillm

.PHONY: nuc-split
nuc-split: nuc-efi
	NUC_SPLIT=1 go test -buildvcs=false -count=1 -v -timeout=100m -run '^TestNucSplitComparison$$' ./cmd/pillm

.PHONY: nuc-banks
nuc-banks: nuc-efi
	NUC_BANK_TEST=1 go test -buildvcs=false -count=1 -v -timeout=6m -run '^TestNucBanks$$' ./cmd/pillm

.PHONY: nuc-headless
nuc-headless: nuc-kit
	NUC_HEADLESS=1 go test -buildvcs=false -count=1 -v -timeout=25m -run '^TestNucHeadless$$' ./cmd/pillm

.PHONY: nuc-nvme
nuc-nvme: nuc-kit
	NUC_NVME=1 go test -buildvcs=false -count=1 -v -timeout=25m -run '^TestNucNVMe$$' ./cmd/pillm

.PHONY: nuc-gpt
nuc-gpt: nuc-kit
	NUC_GPT=1 go test -buildvcs=false -count=1 -v -timeout=25m -run '^TestNucGPT$$' ./cmd/pillm
