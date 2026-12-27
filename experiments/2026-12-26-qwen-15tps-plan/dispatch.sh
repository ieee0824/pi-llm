#!/bin/bash
# Exercise the real ARM preparation code and choose the program entry point.
# Only replace the QPU doorbell and wait. QEMU does not emulate VideoCore.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
d=experiments/2026-12-25-qwen-ffn-redesign
b=build/qwen-goal
j=ja/sarashina
mode=${1:-chain}
link=()
case "$mode" in
    entries|entriesorder|entrieslex|entriesold|relayjobs1|relayjobs1old|relayjobs2|relayjobs2old|snapshot|snapshotold)
        opt=(-DQWEN_PING -DQWEN_CASCADE -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR
             -DQWEN_FEED -DQWEN_FEED_TILE -DQWEN_CONDENSE -DQWEN_ROTATE -DQWEN_STABLE_DUO
             -DQWEN_SOLO=12 -DQWEN_PREFIX=18 -DQWEN_DIRECT_O)
        if [[ $mode == entriesorder ]];then opt+=(-DQW_ORDER=1);fi
        if [[ $mode == entrieslex || $mode == relayjobs* || $mode == snapshot* ]];then
            opt+=(-DQWEN_FILL_ARM -DQWEN_LEX -DQWEN_LINES)
        fi
        if [[ $mode == relayjobs1* ]];then opt+=(-DTRACE_SOLO);fi
        if [[ $mode == relayjobs2* ]];then opt+=(-DTRACE_PAIR);fi
        src=entries
        if [[ $mode == snapshot* ]];then src=snapshot;fi ;;
    fill16|fill32|fillarm|storearm)
        opt=(-DQWEN_PING -DQWEN_CASCADE -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR
             -DQWEN_FEED -DQWEN_FEED_TILE -DQWEN_CONDENSE -DQWEN_ROTATE -DQWEN_STABLE_DUO)
        if [[ $mode == storearm ]];then
            opt+=(-DQWEN_FILL_ARM)
        else
            j=$(cat "$b/$mode/srcdir.txt")
        fi
        src=fill ;;
    lines64|lines128|lines192)
        j=$(cat "$b/$mode/srcdir.txt")
        opt=(-DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR); src=inputs ;;
    fetch0|fetch32|fetch64|fetch96|fetch128|fetch160|fetch192|fetch224|fetch256|fetch320|fetchc|fetchm)
        j=$(cat "$b/$mode/srcdir.txt")
        opt=(); src=fetch ;;
    bounded) opt=(); src=fetch ;;
    chain) opt=(-DQWEN_CHAIN_GATE -DQWEN_CHAIN_DOWN); src=dispatch ;;
    relayp8|relayp28|relays12|relays28|relaybothp|relayboths)
        opt=(-DQWEN_PING -DQWEN_CASCADE -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR
             -DQWEN_FEED -DQWEN_FEED_TILE -DQWEN_CONDENSE -DQWEN_ROTATE -DQWEN_STABLE_DUO)
        case "$mode" in
            relayp*) opt+=(-DQWEN_PREFIX="${mode:6}");src=prefix ;;
            relays*) opt+=(-DQWEN_SOLO="${mode:6}");src=solo ;;
            relaybothp) opt+=(-DQWEN_SOLO=28 -DQWEN_PREFIX=28);src=prefix ;;
            relayboths) opt+=(-DQWEN_SOLO=28 -DQWEN_PREFIX=28);src=solo ;;
        esac ;;
    combined16|combined28)
        opt=(-DQWEN_PREFIX="${mode:8}" -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR -DQWEN_FEED -DQWEN_FEED_TILE
             -DQWEN_CONDENSE -DQWEN_ROTATE -DQWEN_STABLE_DUO); src=prefix ;;
    prefix8|prefix12|prefix16|prefix18|prefix20|prefix22|prefix24|prefix28) opt=(-DQWEN_PREFIX="${mode:6}"); src=prefix ;;
    cluster1|cluster2|cluster3|cluster4|cluster6|cluster12)
        opt=(-DQWEN_CLUSTER="${mode:7}"); src=cluster ;;
    inputs) opt=(-DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR); src=inputs ;;
    peel) opt=(-DQWEN_PING); src=peel ;;
    cascade) opt=(-DQWEN_PING -DQWEN_CASCADE); src=peel ;;
    overfeed|panel256|panelreg)
        opt=(-DQWEN_PING -DQWEN_CASCADE -DQWEN_FEED -DQWEN_FEED_TILE
             -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR -DQWEN_CONDENSE
             -DQWEN_ROTATE -DQWEN_STABLE_DUO); src=peel
        if [[ $mode == panel256 ]];then opt+=(-DQWEN_PANEL=256); src=panel;fi
        if [[ $mode == panelreg ]];then opt+=(-DQWEN_PANEL=8); src=panel;fi ;;
    lines) opt=(-DQWEN_BORROW_ONE -DQWEN_LINES); src=inputs ;;
    clean) opt=(-DQWEN_CLEAN_ONLY); src=clean ;;
    project) opt=(-DQWEN_FOLD_QKV -DQWEN_FOLD_O); src=project ;;
    condense) opt=(-DQWEN_CONDENSE); src=condense ;;
    dual1|dual4) opt=(-DQWEN_CONDENSE -DQWEN_PREPARED_DUAL="${mode:4}"); src=condense ;;
    ahead8) opt=(-DQWEN_AHEAD8); src=ahead ;;
    spanwarm) opt=(-DQWEN_WARM_SPAN=16); src=warm ;;
    linewarm) opt=(-DQWEN_WARM_SPAN=1); src=warm ;;
    downwarm) opt=(-DQWEN_WARM_DOWN); src=warm ;;
    matwarm) opt=(-DQWEN_WARM_SPAN=1 -DQWEN_WARM_DOWN); src=warm ;;
    mix8)
        opt=(-DQWEN_AHEAD8 -DQWEN_CONDENSE -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR
             -DQWEN_FEED -DQWEN_FEED_TILE -DQWEN_ROTATE -DQWEN_STABLE_DUO); src=ahead ;;
    order[123]) opt=(-DQWEN_STABLE_DUO -DQWEN_ROTATE -DQWEN_ATTN_ORDER="${mode:5}"); src=order ;;
    fan10|fan12) opt=(-DQWEN_STABLE_DUO -DQWEN_ROTATE -DQWEN_ATTN_FAN="${mode:3}"); src=order ;;
    bridge|bridgepld)
        opt=(-DQWEN_DIRECT_O -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR
             -DQWEN_STABLE_DUO -DQWEN_ROTATE -DQWEN_CONDENSE -DQWEN_FEED -DQWEN_FEED_TILE); src=bridge ;;
    hint32|hint64) opt=(-DQWEN_EDGE_HINT="${mode:4}"); src=stream ;;
    mix5|mix5-feed|batch64|batch128|batch384|batch512|batch768|batch1152)
        opt=(-DQWEN_CONDENSE -DQWEN_BORROW_ONE -DQWEN_PREFETCH_PAIR
             -DQWEN_FEED -DQWEN_FEED_TILE -DQWEN_ROTATE -DQWEN_STABLE_DUO)
        if [[ "$mode" == batch* ]];then
            j=$(cat "$b/$mode/srcdir.txt")
            opt+=("-DTEST_STEP=${mode:5}")
        fi
        if [[ "$mode" == mix5 ]];then src=condense; else src=feed;fi ;;
    stripe[12]|stripe[12]p) opt=(-DQWEN_STRIPE="${mode:6:1}"); src=stripe
        if [[ "$mode" == *p ]];then opt+=(-DQWEN_STRIPE_PAIR);fi ;;
    head) opt=(-DQWEN_RAW_HEAD); src=head ;;
    fringe) opt=(-DQWEN_FRINGE); src=stream ;;
    solo12|solo20|solo28) opt=(-DQWEN_SOLO="${mode:4}" -DQWEN_BORROW_ONE); src=solo ;;
    rankread) opt=(-DQWEN_READ_RANK); src=vocab ;;
    lex) opt=(-DQWEN_LEX); src=lex ;;
    lexread) opt=(-DQWEN_LEX -DQWEN_READ_PICKED); src=lex ;;
    pickread) opt=(-DQWEN_READ_PICKED); src=vocab ;;
    vocabread) opt=(-DQWEN_READ_RANK -DQWEN_READ_PICKED); src=vocab ;;
    feed|tile) opt=(-DQWEN_FEED); src=feed
        if [[ "$mode" == tile ]]; then opt+=(-DQWEN_FEED_TILE); fi ;;
    *) exit 2 ;;
esac
a=$b/dispatch-$mode
mkdir -p "$a"
inputs=build/qwen-ffn-redesign/inputs.bin
[[ -f "$inputs" ]] || bash "$d/inputs.sh"
test "$(wc -c < "$inputs")" -eq 1277952
target=armv6-none-eabihf
lib=$b/work/target/$target/release
rlib() {
    local object
    object=$(llvm-ar t "$lib/libsarashina_zero.a"|awk -v name="$1-" '!matched && index($0,name)==1 {print; matched=1}')
    test -n "$object"
    printf '%s/deps/lib%s.rlib' "$lib" "${object%%.*}"
}
core=$(rlib core)
builtins=$(rlib compiler_builtins)
arm=(--target=arm-none-eabi -mcpu=arm1176jzf-s -mfpu=vfp -mfloat-abi=hard)
if [[ $src == bridge ]];then
    hint=0
    if [[ $mode == bridgepld ]];then hint=1;fi
    sed -e 's/{{/{/g' -e 's/}}/}/g' -e "s/{hint}/$hint/g" "$j/src/qwen/bridge.S" > "$a/bridge.S"
    clang "${arm[@]}" -c "$a/bridge.S" -o "$a/bridge.o"
    link+=(-C link-arg="$a/bridge.o")
fi
if [[ "$src" == fetch ]]; then
    echo '.arm
.fpu vfp
.text' > "$a/check.S"
    if [[ $mode == bounded ]]; then
        sed -n 's/^.*"\(\.set QW_BOUNDED_HINT,[0-9]*\)".*/\1/p' "$j/src/qwen/accel.rs" >> "$a/check.S"
        grep -qx '.set QW_BOUNDED_HINT,128' "$a/check.S"
    fi
    sed -n -e '/^    \.global qw_copy_checked$/,/^    \.size qw_copy_checked,/p' \
        -e '/^    \.global qw_mul_checked$/,/^    \.size qw_mul_checked,/p' "$j/src/qwen/accel.rs" |
        sed -e 's/{{/{/g' -e 's/}}/}/g' -e 's/{early}/1/g' >> "$a/check.S"
    clang "${arm[@]}" -c "$a/check.S" -o "$a/check.o"
    link+=(-C link-arg="$a/check.o")
fi
if [[ "$src" == feed || "$src" == panel || "$mode" == combined* || "$mode" == relay* || $src == snapshot ]]; then
    # Use the previous production multiplication as an independent oracle.
    echo '.arm
.fpu vfp
.text' > "$a/ref.S"
    sed -n '/^    \.global qw_mul_checked$/,/^    \.size qw_mul_checked,/p' "$j/src/qwen/accel.rs" |
        sed -e 's/{{/{/g' -e 's/}}/}/g' -e 's/{early}/1/g' >> "$a/ref.S"
    grep -q '^qw_mul_checked:' "$a/ref.S"
    clang "${arm[@]}" -c "$a/ref.S" -o "$a/ref.o"
    if [[ $src == panel ]]; then
        { echo '.set FEED_SPAN,1'; cat "$j/src/qwen/feed.S"; } >"$a/feed.S"
        clang "${arm[@]}" -c "$a/feed.S" -o "$a/feed.o"
    else
        clang "${arm[@]}" -c "$j/src/qwen/feed.S" -o "$a/feed.o"
    fi
    link+=(-C link-arg="$a/ref.o" -C link-arg="$a/feed.o")
fi
clang "${arm[@]}" -DSARASHINA -c start.S -o "$a/start.o"
sed '/^#ifdef SARA_QPU/,$d' "$j/hal.c" > "$a/captured.h"
if [[ $src == entries || $src == snapshot ]];then
    # Retain the complete dispatch loop, including every conditional
    # program override. Only MMIO is replaced by ordinary RAM.
    echo 'static volatile u32 *entry_reg(u32);' >> "$a/captured.h"
    if [[ $mode == relayjobs* ]];then
        echo '#pragma once
static const u32 *sent; static u32 starts,workers_seen;
static void checked_launch(const u32 *,u32);' >> "$a/captured.h"
        # Redirect the callers after the unmodified submission loop.
        sed '/^u32 hal_q_wait(void) {/i\
#define q_start checked_launch
/^u32 hal_q_wait(void) {/a\
  q_pending=0; return q_error;
' "$j/qpu.h" > "$a/mmio.h"
        echo '#undef q_start' >> "$a/mmio.h"
        test "$(grep -c 'q_pending=0; return q_error;' "$a/mmio.h")" -eq 1
    elif [[ $src == snapshot ]];then
        echo 'static u32 record_wait(void);' >> "$a/captured.h"
        sed '/^u32 hal_q_wait(void) {/a\
  return record_wait();
' "$j/qpu.h" > "$a/mmio.h"
        grep -Fq 'return record_wait();' "$a/mmio.h"
    else
        cp "$j/qpu.h" "$a/mmio.h"
    fi
    sed 's/^#define QV3D(off).*/#define QV3D(off) (*entry_reg(off))/' "$a/mmio.h" >> "$a/captured.h"
    grep -Fq 'QV3D(0x430) = q_shared(entry);' "$a/captured.h"
    grep -Fq '#define QV3D(off) (*entry_reg(off))' "$a/captured.h"
    if [[ $mode == entriesold || $mode == relayjobs*old || $mode == snapshotold ]];then
        # Negative control only in the RAM-backed queue test. Never build
        # a firmware image with the old, overwritten single-position entry.
        sed 's/entry=q_prefix_entry(entry,idx);/entry=q_prefix_entry(code,idx);/' "$a/captured.h" > "$a/negative.h"
        grep -Fq 'entry=q_prefix_entry(code,idx);' "$a/negative.h"
        cp "$a/negative.h" "$a/captured.h"
    fi
else
echo 'static const u32 *sent; static u32 starts,workers_seen;' >> "$a/captured.h"
if [[ "$src" == prefix || "$src" == solo ]]; then
  echo 'static void prefix_capture(const u32 *,u32);' >> "$a/captured.h"
fi
sed '/^static void q_start(const u32 \*code, u32 workers) {/a\
  #if defined(QWEN_CASCADE) && defined(QWEN_FEED)\
  q_cascade_source=0;\
  #endif\
  #if defined(QWEN_PREFIX) || defined(QWEN_SOLO)\
  prefix_capture(code,workers);\
  #endif\
  q_pending=workers; workers_seen=workers; sent=code; starts++; return;
/^u32 hal_q_wait(void) {/a\
  q_pending=0; return q_error;
' "$j/qpu.h" >> "$a/captured.h"
test "$(grep -c 'sent=code; starts++;' "$a/captured.h")" -eq 1
test "$(grep -c 'q_pending=0; return q_error;' "$a/captured.h")" -eq 1
fi
defs=(-DQWEN -DQWEN_BURST -DQWEN_CROSS -DQWEN_FAST -DQWEN_FLOW -DQWEN_FOUR -DQWEN_HI
      -DQWEN_ISSUE=2 -DQWEN_LOOP -DQWEN_MAP -DQWEN_ONLINE -DQWEN_PIPE -DQWEN_PLANE
      -DQWEN_RANK -DQWEN_READ=2 -DQWEN_RESCUE -DQWEN_SETUP=3 -DQWEN_SHARE_KV
      -DQWEN_SIX -DQWEN_STREAM -DQWEN_TRIO -DQWEN_WIDE -DSARASHINA -DSARA_DEV
      -DSARA_INPUT_REUSE -DSARA_QPU -DSARA_PITCH -DSARA_EP0 -DSARA_DIRECT
      -DSARA_PAIR_Q4 -DSARA_QUAD_Q4 -DSARA_QUAD_MIN=9 -DSARA_TMU_AHEAD
      -DQWEN_ROW=2 -DQWEN_LATCH_octave -DQWEN_EDGE2 -DQWEN_ROW_STAGE -DQWEN_ROW_WIDE
      -DQWEN_SUFFIX_READ=3)
clang "${arm[@]}" "${defs[@]}" "${opt[@]}" -I"$j" -I"$a" -ffunction-sections -fdata-sections \
    -O3 -ffreestanding -Wall -Wextra -Werror -Wno-unused-function -c "$p/$src.c" -o "$a/submit.o"
rustc +nightly-2026-02-12 --edition 2021 --target "$target" -C target-cpu=arm1176jzf-s \
    -C opt-level=3 -C panic=abort --cfg 'feature="qwen-row"' --cfg 'feature="qwen-plane"' \
    -L dependency="$lib/deps" --extern core="$core" --extern compiler_builtins="$builtins" \
    -C link-arg=-Tlink.ld -C link-arg=--defsym=__model_start=0x05000000 \
    -C link-arg="$a/start.o" -C link-arg="$a/submit.o" ${link[@]+"${link[@]}"} "$d/dispatch.rs" -o "$a/chain.elf"
rc=0
if [[ $src == snapshot ]];then exec 4>"$a/calls.hex";else exec 4>&2;fi
qemu-system-arm -M raspi0 -display none -serial null -monitor none \
    -device "loader,file=$inputs,addr=0x08000000,force-raw=on" \
    -semihosting-config enable=on,target=native -kernel "$a/chain.elf" 2>&4 || rc=$?
exec 4>&-
if [[ $mode == entriesold || $mode == relayjobs1old ]];then
    line=$(awk '/VERIFY\(pc\[i\]/{print NR}' "$p/entries.c")
    [[ $rc == "$line" ]] || { echo "wrong negative control status=$rc expected=$line" >&2;exit 1; }
    echo "PASS ARM1176 $mode rejected overwritten entry at line $line"
    exit 0
fi
if [[ $rc != 250 ]]; then echo "dispatch failure line/status=$rc" >&2; exit 1; fi
if [[ $src == snapshot ]];then
    test "$(grep -c '^51505541' "$a/calls.hex")" -eq 96
    echo "PASS ARM1176 $mode 96 captured queues (QPU execution must be verified separately)"
elif [[ $mode == relayjobs* ]];then
    echo "PASS ARM1176 $mode 24 layers, descriptors to queue, uniform and program addresses, sentinels, faults"
elif [[ "$src" == entries ]];then
    echo "PASS ARM1176 $mode 8 queues, 88 launch addresses, uniform order, single and paired tails"
elif [[ "$mode" == chain ]];then
    echo 'PASS ARM1176 chain layers=24 2 projections 12 workers reference descriptors, inputs, poison, bounds, errors'
elif [[ "$src" == lex ]];then
    echo "PASS ARM1176 $mode embedding, 195 full panels, widths 1..16, sketch, gather, guards"
elif [[ "$src" == fill ]];then
    echo "PASS ARM1176 $mode 2816 fills, 0..65 and 22 sizes, 16 alignments, both sentinels, guards, FPSCR"
elif [[ "$src" == solo ]];then
    echo "PASS ARM1176 $mode 24 layers x 12 workers, raw single, copy and borrow, tail, invalid seeds"
elif [[ "$src" == prefix ]];then
    echo "PASS ARM1176 $mode 24 layers x 12 workers, raw and staged inputs, resume, poison, partial and failed jobs"
elif [[ "$src" == cluster ]];then
    echo "PASS ARM1176 $mode wide and partial panels, 12 workers, input widths 1..16, raw and staged, bounds"
elif [[ $src == panel ]];then
    echo "PASS ARM1176 $mode 24 layers x 9728 values, two banks, guards, bad calls, nonfinite inputs and FPSCR"
elif [[ "$mode" == cascade || "$mode" == overfeed ]];then
    echo "PASS ARM1176 $mode gate/up, 24 layers x 12 workers, four panels, two widths, tags, bounds"
elif [[ "$src" == peel ]];then
    echo "PASS ARM1176 peel gate, 24 layers x 12 workers, both cuts, 2 banks, raw and staged, bounds"
elif [[ "$src" == fetch ]];then
    echo "PASS ARM1176 $mode checked copy and product, ranges 8..4864, non-finite, guards and FPSCR"
elif [[ "$mode" == clean ]];then
    echo 'PASS ARM1176 clean selection, output ownership, fallback predicate, bounds, errors'
elif [[ "$mode" == project ]];then
    echo 'PASS ARM1176 QKV and O, 24 layers, row formats, alternating inputs, guards and errors'
elif [[ "$src" == bridge ]];then
    echo "PASS ARM1176 $mode 24 layers, direct main and tail, same address normal, 7168 invalid floats, 11 invalid jobs"
elif [[ "$src" == order ]];then
    echo "PASS ARM1176 $mode 4096 singles, 4095 pairs, causal K/V, original heads, output coverage, errors"
elif [[ "$mode" == fringe ]];then
    echo "PASS ARM1176 $mode single gate/up and down, descriptors and pair fallback"
elif [[ "$src" == stream ]];then
    echo "PASS ARM1176 $mode paired down, 8 workers, bounded input prefetch, stage, raw singles and gate"
elif [[ "$src" == warm ]];then
    echo "PASS ARM1176 $mode 24 layers, 12 workers, 1536/3072/4608+768 rows, input limits and raw singles"
elif [[ "$src" == ahead ]];then
    echo "PASS ARM1176 $mode 24 layers x 12 workers, raw down, packed pairs and unrelated projections"
elif [[ "$src" == condense ]];then
    echo 'PASS ARM1176 wide single, 24 layers, staged and stale references, guards, alternate paths'
elif [[ "$src" == stripe ]];then
    echo "PASS ARM1176 $mode 12 programs x 12 worker counts, permutation and scope"
elif [[ "$src" == feed ]];then
    echo "PASS ARM1176 $mode 24 layers x 9728 gate + raw, both submissions, FPSCR, guards, stale pointers, failures"
elif [[ "$src" == head ]];then
    echo 'PASS ARM1176 raw head paired 34 heights, single and prefill controls, start/stride/jump for all workers'
elif [[ "$src" == vocab ]];then
    echo "PASS ARM1176 $mode QW41 rank heights, partial gather, 128-column projection stays shared, guards"
else
    echo 'PASS ARM1176 inputs 24 layers raw, fallback, paired, alternating, guards'
fi
