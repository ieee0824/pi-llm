#!/bin/bash
# Build a separate bare-metal CPU image only for -M raspi0.
set -euo pipefail
d="${KV_ARM_DIR:-$PWD/build/sarashina/kv2048}"
target=armv6-none-eabihf
src=ja/sarashina
export SARA_ASSETS="$d/assets"
export PATH="/opt/homebrew/opt/llvm/bin:/opt/homebrew/opt/lld/bin:$PATH"
test -f "$SARA_ASSETS/index.rs"
link="${LD_LLD:-$(command -v ld.lld || echo /opt/homebrew/opt/lld@20/bin/ld.lld)}"
RUSTFLAGS="-C target-cpu=arm1176jzf-s" cargo +nightly-2026-02-12 build --locked \
  -Zbuild-std=core -Zbuild-std-features=compiler-builtins-mem --target "$target" \
  --manifest-path "$src/Cargo.toml" --features kv-eval --release --target-dir "$d/target"
for obj in start cache; do
  clang --target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard \
    -DSARASHINA -DSARA_KV_EVAL -c "$obj.S" -o "$d/$obj.o"
done
"$link" --gc-sections --defsym=__model_start=0x01800000 -T link.ld -Map="$d/kernel.map" \
  "$d/start.o" "$d/cache.o" "$d/target/$target/release/libsarashina_zero.a" -o "$d/kernel.elf"
llvm-objcopy -O binary "$d/kernel.elf" "$d/kernel.img"
llvm-size "$d/kernel.elf"
