#!/bin/bash
# Two private builds of the same four-stage FFN. Unlike qwen-widths
# (one full gate/up per layer), tag the four jobs by row count AND bank.
set -euo pipefail
cd "$(dirname "$0")/../.."
trial=${1:?concur or serial}
case $trial in concur) defer=false ;; serial) defer=true ;; *) exit 2;; esac
root=build/qwen-goal/$trial/test-tree
src=ja/sarashina
dst=$root/$src
mkdir -p "$root"/{ja/hundred,qpu}
cp -R "$src" "$root/ja/"
cp uart.h usb.h prompt.h "$root/"
cp qpu/*.h "$root/qpu/"
cp ja/hundred/sd_pio.h "$root/ja/hundred/"
awk -v defer="$defer" '
    /^    fn count_job<const GATE/ { sub(/self, n: usize/,"self, n: usize, panel: Option<usize>"); args++ }
    /^            if hal_q_count_stop\(c.as_mut_ptr\(\)\) != 0 \{/ && args && !sampled {
        print
        print "                if let Some(idx) = panel { add_width(idx,n,&c); }"
        sampled++
        next
    }
    /^        during\(y\);$/ {
        print "        let panel=match (jobs.bank,self.rows) {"
        print "            (1,1536)=>Some(0), (2,3072)=>Some(1),"
        print "            (1,3072)=>Some(2), (2,1536)=>Some(3),"
        print "            _=>None,"
        print "        };"
        print "        let after=if " defer " && panel.is_some() { Some(during) } else {during(y); None};"
        delayed++
        next
    }
    /^        self.count_job::<GATE>\(n\);$/ {
        print "        self.count_job::<GATE>(n,panel);"
        print "        if err==0 {if let Some(callback)=after{callback(y);}}"
        run++
        next
    }
    /^#\[cfg\(all\(feature = "qwen-widths", target_os = "none"\)\)\]$/ {
        sub(/qwen-widths/,"qwen-shapes")
        vis++
    }
    {print}
    END{if(args!=1||sampled!=1||delayed!=1||run!=1||vis!=2)exit 1}
' "$src/src/qwen/accel.rs" >"$dst/src/qwen/accel.rs"
# Reuse the output format for the four dedicated counter slots.
awk '
    /#\[cfg\(feature = "qwen-widths"\)\]/ {
        sub(/qwen-widths/,"qwen-shapes")
        c++
    }
    {print}
    END{if(c!=2)exit 1}
' "$src/src/usb.rs" >"$dst/src/usb.rs"
echo "$dst"
