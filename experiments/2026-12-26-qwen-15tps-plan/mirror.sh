#!/bin/bash
# Make a private build with a second, read-only QPU job. No normal
# firmware can request a remapped weight address.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
trial=${1:-mirror}
case $trial in mirror|sweep) ;; *) exit 2 ;; esac
root=build/qwen-goal/$trial/test-tree
src=ja/sarashina
dst=$root/$src
mkdir -p "$root"/{ja/hundred,qpu}
cp -R "$src" "$root/ja/"
cp uart.h usb.h prompt.h "$root/"
cp qpu/*.h "$root/qpu/"
cp ja/hundred/sd_pio.h "$root/ja/hundred/"
cp "$p/$trial.rs" "$dst/src/qwen/mirror.rs"
if [[ $trial == sweep ]]; then
    cp "$p/sweep.h" "$p/sweep.inc" "$dst/"
    sed -e '/^static const u32 QALIGN q_span1\[\]={/i\
static const u32 QALIGN sweep_code[] = {\
#include "sweep.inc"\
};
' -e '/^  clean(q_span1,sizeof q_span1);/a\
  clean(sweep_code,sizeof sweep_code);
' "$src/qpu.h" > "$dst/qpu.h"
    grep -q '^  clean(sweep_code,sizeof sweep_code);' "$dst/qpu.h"
    echo '#include "sweep.h"' >> "$dst/qpu.h"
else
awk '
    /^static void q_poll\(void\) \{/ {
        start++
        print "static u32 mirror_lane[12], mirror_armed;"
        print "u32 hal_q_mirror(const u32 *src) {"
        print "  if(!src) {u32 prev=mirror_armed; mirror_armed=0; return prev;}"
        print "  if(q_pending || mirror_armed || q_error) return 1;"
        print "  for(u32 j=0;j<12;j++) {if(src[j]>=12)return 1; mirror_lane[j]=src[j];}"
        print "  mirror_armed=1; return 0;"
        print "}"
    }
    {print}
    /^      u\[5\]=m\*4;$/ {
        probe++
        print "      if(mirror_armed) {"
        print "        if(workers!=12 || slots!=8 || m!=4608 || k!=896 || n<1 || n>2) return 12;"
        print "        u[2]=u[2]-64*i+64*mirror_lane[i];"
        print "        if(i==11)mirror_armed=0;"
        print "      }"
    }
    END{if(start!=1||probe!=1)exit 1}
' "$src/qpu.h" > "$dst/qpu.h"
fi
awk '
    /^        let scales = self.scales.as_ptr\(\);$/ {
        print
        print "        let mirrored=if self.rows==4608 && self.cols==896 && !GATE {"
        print "            unsafe {mirror::measure(n,p,scales,x.as_ptr(),&jobs)?}"
        print "        } else {None};"
        start++
        next
    }
    {print}
    /^        let out = unsafe \{ hal_q_output\(len as u32\) \};$/ {
        probe++
        print "        if !out.is_null() { if let Some(i)=mirrored {unsafe {mirror::compare(i,n,out);}} }"
    }
    END{
        if(start!=1||probe!=1)exit 1
        print "#[cfg(target_os=\"none\")]"
        print "#[path=\"mirror.rs\"]"
        print "pub(crate) mod mirror;"
    }
' "$src/src/qwen/accel.rs" >"$dst/src/qwen/accel.rs"
sed -e 's/feature = "qwen-bus"/feature = "qwen-widths"/g' \
    -e 's/accel::bus::/accel::mirror::/g' -e 's/" b{index}_{field}/" z{index}_{field}/' \
    "$src/src/usb.rs" >"$dst/src/usb.rs"
test "$(grep -c accel::mirror:: "$dst/src/usb.rs")" -eq 3
grep -q ' z{index}_{field}' "$dst/src/usb.rs"
echo "$dst"
