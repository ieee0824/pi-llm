#!/bin/bash
# Read only. Retain the existing on-demand boost and its return to idle.
set -euo pipefail
cd "$(dirname "$0")/../.."
root=build/qwen-goal/clocks/test-tree
src=ja/sarashina
dst=$root/$src
mkdir -p "$root"/{ja/hundred,qpu}
cp -R "$src" "$root/ja/"
cp uart.h usb.h prompt.h "$root/"
cp qpu/*.h "$root/qpu/"
cp ja/hundred/sd_pio.h "$root/ja/hundred/"
cat >>"$dst/hal.c" <<'EOF'

// ID 8, Get clock rate measured, requested, max and min.
u32 hal_sdram_read(u32 index) {
    static const u32 tags[4]={0x30047,0x30002,0x30004,0x30007};
    return index<4 ? clock_property(tags[index],8) : ~0u;
}
EOF
awk '
    /^    fn hal_arm\(\)/ {
        print "    fn hal_sdram_read(index:u32) -> u32;"
        api++
    }
    /^    let mut first = 0;$/ {
        print "    let (ram0,req0)=unsafe{(hal_sdram_read(0),hal_sdram_read(1))};"
        before++
    }
    /^        hal_boost_end\(\);$/ && !after {
        print "        ram1=hal_sdram_read(0); req1=hal_sdram_read(1);"
        after++
    }
    {print}
    /^    let mut first = 0;$/ {print "    let (ram1,req1);"}
    /"STATS tokens=\{count\} eos=/ {
        print "    let (ram2,req2,maxram,minram) = unsafe{(hal_sdram_read(0),hal_sdram_read(1),hal_sdram_read(2),hal_sdram_read(3))};"
        print "    say!(out,\" sdram_start={ram0} sdram_end={ram1} sdram_idle={ram2} sdram_request_start={req0} sdram_request_end={req1} sdram_request_idle={req2} sdram_max={maxram} sdram_min={minram}\");"
        stats++
    }
    END{if(api!=1||before!=1||after!=1||stats!=1)exit 1}
' "$src/src/usb.rs" > "$dst/src/usb.rs"
echo "$dst"
