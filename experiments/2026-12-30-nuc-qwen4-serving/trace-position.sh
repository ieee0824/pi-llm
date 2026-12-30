#!/bin/bash
# Limit the development callback to a single position. The uninstrumented
# run-all path remains the reference and is compared byte-for-byte afterwards.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=${1:?diagnostics directory}
case ${2:-intervals} in
    intervals) pos=115; limit=40 ;;
    platform) pos=136; limit=4 ;;
    *) echo "unexpected trace case" >&2; exit 2 ;;
esac
m=${Q4_CACHE:?verified Cache model directory}
revision=e7cf044795a45a80a7882f2399a462ab7135e521
w=build/nuc/qwen-moe
src="$w/llama-$revision"
out="$w/llama-out"
test "$(git -C "$src" rev-parse HEAD)" = "$revision"
git -C "$src" diff --quiet HEAD --
test ! -e "$d/mac.bin" && test ! -e "$d/check.f32" || exit 1
sed '/auto \&trace = \*static_cast<Trace \*>(context);/a\
    if (ask \&\& trace.pos != '"$pos"') return false;
' experiments/2026-12-29-nuc-qwen-moe/reference.cpp > "$d/position.cpp"
grep -qF "if (ask && trace.pos != $pos) return false;" "$d/position.cpp"
/usr/bin/clang++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$src/include" -I"$src/ggml/include" \
    "$d/position.cpp" -L"$out/bin" -Wl,-rpath,"$PWD/$out/bin" -lllama -lggml -lggml-base -o "$d/position"
"$d/position" "$m/Qwen4-35B-A3B-Q4_K_M-00001-of-00003.gguf" run-all "$limit" "$d/check.f32" "$d/mac.bin" \
    < "$d/ids.txt" > "$d/check.txt" 2> "$d/check.log"
head -n "$limit" "$d/mac.txt" | cmp - "$d/check.txt"
head -c "$((limit*248320*4))" "$d/all.f32" | cmp - "$d/check.f32"
echo Q4_TRACE_OK
