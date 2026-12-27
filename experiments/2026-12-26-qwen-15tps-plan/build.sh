#!/bin/bash
# Keep the deployed binary and QW41 untouched. Every variant has a distinct image.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=build/qwen-goal
w="$b/work"
a=experiments/2026-12-25-qwen-10tps/assets
name=${1:?base or profile}
src=ja/sarashina
backoff=0
mix5=,qwen-borrow-one,qwen-prefetch-pair,qwen-feed-tile,qwen-rotate,qwen-stable-duo,qwen-condense,qwen-ranked
staged=$mix5,qwen-cascade,qwen-prefix18,qwen-solo12,qwen-lines,qwen-bounded,qwen-mac
passo=$staged,qwen-angles,qwen-direct-o
passadd=$passo,qwen-add-o,qwen-add-down
turnadd=$staged,qwen-angles,qwen-heads,qwen-scatter,qwen-add-o,qwen-add-down
lexfill=,qwen-lex,qwen-lex-tile,qwen-fill-arm
case "$name" in
  meter)
    tuned=$(sed -n 's/^QW_TUNED := //p' ja/sarashina/qwen.mk)
    [[ $tuned == qwen-* && $tuned != *qwen-timing* && $tuned != *qwen-phases* ]]
    extra=,$tuned,qwen-timing ;;
  staged3) extra=$staged ;;
  storearm) extra=$mix5,qwen-cascade,qwen-fill-arm ;;
  passo2) extra=$passo ;;
  passadd2) extra=$passadd ;;
  turnadd2) extra=$turnadd ;;
  joinpass|joinpassr|joinadd|joinaddr|jointurn|jointurnr)
    case "$name" in
      joinpass*) extra=$passo$lexfill ;;
      joinadd*) extra=$passadd$lexfill ;;
      jointurn*) extra=$turnadd$lexfill ;;
    esac
    if [[ $name == *r ]]; then extra+=,qwen-route-price; fi ;;
  mix5) extra=$mix5 ;;
  bounded) extra=,qwen-bounded ;;
  panel256) extra=$mix5,qwen-cascade,qwen-panel-256 ;;
  panelreg) extra=$mix5,qwen-cascade,qwen-panel-reg ;;
  fill16|fill32|fillarm)
    src=$(bash "$(dirname "$0")/hints.sh" "$name")
    extra=$mix5,qwen-cascade ;;
  # Stress the maximum hand-off sizes in QEMU before selecting lengths.
  relaymax2) extra=$mix5,qwen-cascade,qwen-prefix28,qwen-solo28,qwen-lines,qwen-lex ;;
  mixprobe) extra=$mix5,qwen-phases,qwen-budget ;;
  width0) extra=,qwen-widths ;;
  width5) extra=$mix5,qwen-widths ;;
  pause) extra=$mix5,qwen-widths; backoff=384 ;;
  dual1|dual4) extra=$mix5,qwen-widths,qwen-$name ;;
  bus) extra=$mix5,qwen-widths,qwen-bus ;;
  mirror) src=$(bash "$(dirname "$0")/mirror.sh"); extra=$mix5,qwen-widths ;;
  sweep) src=$(bash "$(dirname "$0")/mirror.sh" sweep); extra=$mix5,qwen-widths ;;
  clocks) src=$(bash "$(dirname "$0")/clocks.sh"); extra=$mix5,qwen-widths ;;
  concur|serial) src=$(bash "$(dirname "$0")/handoff.sh" "$name"); extra=$mix5,qwen-cascade,qwen-shapes ;;
  mix5r) extra=$mix5,qwen-route-price ;;
  ahead8) extra=,qwen-ahead8 ;;
  mix8) extra=$mix5,qwen-ahead8 ;;
  spanwarm) extra=,qwen-warm-wide ;;
  linewarm) extra=,qwen-warm-line ;;
  downwarm) extra=,qwen-warm-down ;;
  matwarm) extra=,qwen-warm-line,qwen-warm-down ;;
  bridge) extra=$mix5,qwen-direct-o ;;
  bridgepld) extra=$mix5,qwen-direct-o-pld ;;
  mixangle) extra=$mix5,qwen-angles ;;
  turnbridge) extra=$mix5,qwen-angles,qwen-direct-o ;;
  shortback|leadback|four|paired|unrolled|shortmix)
    src=$(bash "$(dirname "$0")/short.sh" "$name")
    extra=
    if [[ $name == shortmix ]];then extra=$mix5; fi ;;
  batch64|batch128|batch384|batch512|batch768|batch1152)
    src=$(bash "$(dirname "$0")/hints.sh" "$name")
    extra=$mix5 ;;
  combined16|combined18|combined20|combined22|combined24|combined28)
    extra=$mix5,qwen-prefix${name:8} ;;
  touch32|touch64|early32|early64|early96|early128)
    src=$(bash "$(dirname "$0")/hints.sh" "$name")
    extra=
    if [[ "$name" == early* ]];then extra=,qwen-receive-single,qwen-receive-pair; fi ;;
  lines64|lines128|lines192|fetch0|fetch32|fetch64|fetch96|fetch128|fetch160|fetch192|fetch224|fetch256|fetch320|fetchc|fetchm)
    src=$(bash "$(dirname "$0")/hints.sh" "$name")
    if [[ "$name" == lines* ]]; then extra=,qwen-prefetch-pair; else extra=; fi ;;
  base|plain) extra= ;;
  profile) extra=,qwen-phases ;;
  down) extra=,qwen-chain-down ;;
  gate) extra=,qwen-chain-gate ;;
  chain) extra=,qwen-chain-down,qwen-chain-gate ;;
  mask) extra=,qwen-mask-overlap ;;
  down-mask) extra=,qwen-chain-down,qwen-mask-overlap ;;
  gate-mask) extra=,qwen-chain-gate,qwen-mask-overlap ;;
  chain-mask) extra=,qwen-chain-down,qwen-chain-gate,qwen-mask-overlap ;;
  skip) extra=,qwen-route-skip ;;
  next) extra=,qwen-route-next ;;
  wide) extra=,qwen-route-wide ;;
  price) extra=,qwen-route-price ;;
  bank1) extra=,qwen-receive-single ;;
  bank2) extra=,qwen-receive-pair ;;
  banks) extra=,qwen-receive-single,qwen-receive-pair ;;
  peel) extra=,qwen-peel ;;
  cascade) extra=,qwen-cascade ;;
  overfeed) extra=$mix5,qwen-cascade ;;
  peelcopy) extra=,qwen-peel-copy ;;
  peellong) extra=,qwen-peel-long ;;
  addo) extra=,qwen-add-o ;;
  adddown) extra=,qwen-add-down ;;
  addboth) extra=,qwen-add-o,qwen-add-down ;;
  addnear) extra=,qwen-add-near ;;
  borrow) extra=,qwen-borrow-one ;;
  prefetch) extra=,qwen-prefetch-pair ;;
  inputs) extra=,qwen-borrow-one,qwen-prefetch-pair ;;
  feed) extra=,qwen-feed ;;
  tile) extra=,qwen-feed-tile ;;
  stable3) extra=,qwen-stable-trio ;;
  stable) extra=,qwen-stable-duo ;;
  rotate) extra=,qwen-rotate ;;
  steady) extra=,qwen-rotate,qwen-stable-duo ;;
  order[123]|fan10|fan12) extra=,qwen-rotate,qwen-stable-duo,qwen-$name ;;
  cover) extra=,qwen-cover ;;
  cover3) extra=,qwen-cover,qwen-stable-trio ;;
  lex) extra=,qwen-lex ;;
  lexwords) extra=,qwen-lex,qwen-lex-words ;;
  lextile) extra=,qwen-lex,qwen-lex-tile ;;
  lexread) extra=,qwen-lex,qwen-read-picked ;;
  flowkv) extra=,qwen-cover,qwen-rotate,qwen-stable-duo ;;
  kvpair) extra=,qwen-kv-pair ;;
  kvburst) extra=,qwen-kv-burst ;;
  angles|heads|scatter) extra=,qwen-$name ;;
  turnmix) extra=,qwen-angles,qwen-heads,qwen-scatter ;;
  head) extra=,qwen-raw-head ;;
  fringe) extra=,qwen-fringe ;;
  solo12|solo20|solo28) extra=,qwen-borrow-one,qwen-$name ;;
  rankread) extra=,qwen-read-rank ;;
  pickread) extra=,qwen-read-picked ;;
  vocabread) extra=,qwen-read-rank,qwen-read-picked ;;
  ranked|bands) extra=,qwen-$name ;;
  scores) extra=,qwen-ranked,qwen-bands ;;
  sums|accum|mac) extra=,qwen-$name ;;
  hint32|hint64) extra=,qwen-$name ;;
  condense) extra=,qwen-condense ;;
  prefix8|prefix12|prefix16|prefix18|prefix20|prefix22|prefix24|prefix28) extra=,qwen-$name ;;
  cluster1|cluster2|cluster3|cluster4|cluster6|cluster12) extra=,qwen-$name ;;
  alternate|halves|alternate2|halves2) extra=,qwen-$name ;;
  stripe1) extra=,qwen-stripe-one ;;
  stripe2) extra=,qwen-stripe-two ;;
  stripe1p) extra=,qwen-stripe-one,qwen-stripe-pair ;;
  stripe2p) extra=,qwen-stripe-two,qwen-stripe-pair ;;
  clean) extra=,qwen-clean-only ;;
  qkv) extra=,qwen-fold-qkv ;;
  o) extra=,qwen-fold-o ;;
  project) extra=,qwen-fold-qkv,qwen-fold-o ;;
  *) echo "Unknown variant: $name" >&2; exit 2 ;;
esac
mkdir -p "$w"/{assets,boot} "$b/$name/boot"
(cd "$a" && shasum -a 256 -c SHA256SUMS)
echo 'a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf  build/qwen/boot/model.sfm' | shasum -a 256 -c -
cp build/qwen/assets/{index.rs,bytes.bin,kinds.bin,merges.bin,offsets.bin,rope.bin,vocab.bin} "$w/assets/"
cp "$a"/{basis128,query128,risk,route,gate-6144}.bin "$w/assets/"
cp "$a/search-draft.bin" "$w/assets/draft.bin"
if [[ ! -e "$w/boot/model.sfm" && ! -L "$w/boot/model.sfm" ]]; then
  ln -s ../../../qwen/boot/model.sfm "$w/boot/model.sfm"
fi
test "$w/boot/model.sfm" -ef build/qwen/boot/model.sfm
feat=$(sed -n 's/^QW_SEARCH := //p' ja/sarashina/qwen.mk)
test -n "$feat"
feat+=,qwen-overlap-ff,qwen-vgate,qwen-early-mul,qwen-plane-qkv,qwen-plane-o
feat+=,qwen-gate-run,qwen-row,qwen-row-stage,qwen-row-wide,qwen-penalty$extra
make -o "$w/assets/index.rs" qwen-kernel SZ_SRC="$src" QW="$w" QW_FEATURES="$feat" \
  QW_BACKOFF="$backoff" QW_BRANCH=1 QW_BURST=1 QW_STREAM=4 QW_PIPE=1 QW_FLOW=1 QW_SHARE_KV=1 QW_TRIO=1 \
  QW_ISSUE=2 QW_SETUP=3 QW_LOOP=1 QW_READ=2 QW_EDGE=2 QW_ROW=2 QW_LATCH=octave QW_SUFFIX_READ=3
cp "$w/boot/kernel.img" "$b/$name/boot/"
cp "$w/kernel.elf" "$b/$name/"
echo "$feat" > "$b/$name/features.txt"
echo "$src" > "$b/$name/srcdir.txt"
shasum -a 256 "$b/$name/boot/kernel.img"
