#!/bin/bash
# Run from the project root after building the pinned reference library.
set -euo pipefail
a=$(dirname "$0")
w=build/nuc/qwen-moe
d="$w/smp/scores"
p=experiments/2026-12-29-nuc-qwen-moe
l="$w/llama-e7cf044795a45a80a7882f2399a462ab7135e521"
mkdir -p "$d"
case "$1" in
  control) export UNCHANGED=1 ;;
  tie|angle|route|split) unset UNCHANGED ;;
  native_angle) export UNCHANGED=1 ;;
  *) exit 2 ;;
esac
test ! -e "$d/$1.f32" && test ! -e "$d/$1.log" || exit 1
python3 - "$p/reference.cpp" "$a/capture.inc" "$d/ref-$1.cpp" <<'PY'
from pathlib import Path
import sys
src,cb,out=map(Path,sys.argv[1:])
s=src.read_text()
snippet=cb.read_text()
if out.stem=="ref-route":
    snippet=s[s.index("static bool capture"):s.index("static uint32_t bits")].replace("bool capture(","bool focus(")+snippet
    snippet=snippet.replace("    const auto has =", """    if (tr.pos==789 || tr.pos==1482) {
        static Trace extra;
        if (!extra.data.is_open()) extra.data.open(std::getenv("FOCUS"), std::ios::binary);
        extra.pos=tr.pos;
        if (focus(t,true,&extra)) {
            if (ask) return true;
            check(focus(t,false,&extra),"focus");
            if (name.find("l_last-")!=0) return true;
        }
    }
    const auto has =""")
out.write_text(s[:s.index("static bool capture")]+snippet+'\n'+s[s.index("static uint32_t bits"):])
PY
out=$w/llama-out
/usr/bin/clang++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$l/include" -I"$l/ggml/include" "$d/ref-$1.cpp" -L"$out/bin" -Wl,-rpath,"$PWD/$out/bin" -lllama -lggml -lggml-base -o "$d/ref-$1"
python3 -c 'import json,sys;print(*json.load(open(sys.argv[1]))["input"])' $w/smp/long4096/ref-edge/result.json >$d/ids

m=${Q4_CACHE:?set Q4_CACHE to the pinned three-shard folder}
if [[ "$1" == split ]]; then
  export DYLD_LIBRARY_PATH="$PWD/$d/split" DYLD_PRINT_LIBRARIES=1
elif [[ "$1" == route ]]; then
  export FOCUS="$PWD/$d/mac.bin" DYLD_LIBRARY_PATH="$PWD/$d/route" DYLD_PRINT_LIBRARIES=1
elif [[ "$1" == *angle ]]; then
  test -f "$d/rope/libggml-cpu.1.dylib"
  export DYLD_LIBRARY_PATH="$PWD/$d/rope" DYLD_PRINT_LIBRARIES=1
fi
"$d/ref-$1" "$m"/Qwen4*00001-of-00003.gguf run 1 "$d/$1.f32" "$d/$1.log" <"$d/ids" 2>"$d/$1.stderr"
unset DYLD_LIBRARY_PATH DYLD_PRINT_LIBRARIES
shasum -a 256 "$d/$1.f32"
