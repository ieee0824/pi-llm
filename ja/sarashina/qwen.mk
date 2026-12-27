# Qwen uses the same ARM USB boot protocol and VideoCore IV direct kernels.
QW := build/qwen
QW_SRC := build/asm-comparison/qwen-0.5b
QW_FLAGS := -DSARASHINA -DSARA_DEV -DQWEN
QW_FOLD ?= 0
QW_BACKOFF ?= 0
QW_ORDER ?= 0
QW_FLAGS += -DQW_ORDER=$(QW_ORDER)
ifeq ($(QW_KEEP_IC),1)
QW_FLAGS += -DQWEN_KEEP_IC
endif
ifeq ($(QW_SHARE_KV),1)
QW_FLAGS += -DQWEN_SHARE_KV
ifeq ($(QW_TRIO),1)
QW_FLAGS += -DQWEN_TRIO
endif
else ifeq ($(QW_TRIO),1)
$(error QW_TRIO=1 requires QW_SHARE_KV=1)
endif
ifneq ($(filter 0 8,$(QW_LAG)),)
QW_FLAGS += -DQWEN_LAG=$(QW_LAG)
endif
QW_PIPE ?= 0
ifeq ($(QW_PIPE),1)
QW_FLAGS += -DQWEN_PIPE
endif
ifneq ($(filter 0 1 2,$(QW_DUO)),)
QW_FLAGS += -DQWEN_DUO=$(QW_DUO) -DQWEN_STREAM
endif
ifeq ($(QW_LOOP),1)
QW_FLAGS += -DQWEN_LOOP
endif
ifeq ($(QW_FLOW),1)
QW_FLAGS += -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter 1 2 3,$(QW_SETUP)),)
QW_FLAGS += -DQWEN_SETUP=$(QW_SETUP)
endif
ifneq ($(filter 1 2,$(QW_END)),)
QW_FLAGS += -DQWEN_END=$(QW_END) -DQWEN_STREAM
endif
ifneq ($(filter 1 2,$(QW_EIGHT)),)
QW_FLAGS += -DQWEN_EIGHT=$(QW_EIGHT) -DQWEN_STREAM
endif
ifneq ($(filter 1 2 3 4 5,$(QW_ISSUE)),)
QW_FLAGS += -DQWEN_ISSUE=$(QW_ISSUE) -DQWEN_STREAM
endif
ifneq ($(filter 1 2 3,$(QW_CHANNEL)),)
QW_FLAGS += -DQWEN_CHANNEL=$(QW_CHANNEL)
endif
# 0xc timed out during the hardware self-test. Never use it for QPU loads.
ifneq ($(strip $(QW_READ)),)
ifneq ($(QW_READ),2)
$(error QW_READ supports 2 only)
endif
QW_FLAGS += -DQWEN_READ=2
endif
ifneq ($(strip $(QW_SUFFIX_READ)),)
ifneq ($(QW_READ):$(QW_SETUP):$(QW_EDGE),2:3:2)
$(error QW_SUFFIX_READ requires QW_READ=2 QW_SETUP=3 QW_EDGE=2)
endif
ifneq ($(words $(QW_SUFFIX_READ)),1)
$(error QW_SUFFIX_READ accepts a single mask)
endif
ifeq ($(filter 1 2 3,$(QW_SUFFIX_READ)),)
$(error QW_SUFFIX_READ uses mask 1 (gate/up), 2 (down) or 3 (both))
endif
QW_FLAGS += -DQWEN_SUFFIX_READ=$(QW_SUFFIX_READ)
endif
ifeq ($(QW_MERGE),1)
QW_FLAGS += -DQWEN_MERGE -DQWEN_STREAM
endif
QW_STREAM ?= 0
ifeq ($(QW_STREAM),4)
QW_FLAGS += -DQWEN_STREAM -DQWEN_FOUR
else ifeq ($(QW_STREAM),1)
QW_FLAGS += -DQWEN_STREAM
endif
QW_BURST ?= 0
ifeq ($(QW_BURST),1)
QW_FLAGS += -DQWEN_BURST
endif
QW_BRANCH ?= 0
QW_FLAGS += -DQW_BACKOFF=$(QW_BACKOFF) -DQW_BRANCH=$(QW_BRANCH)
# QW_FOLD selects the historical Y1 schedule unless features are explicit.
QW_FEATURES ?= $(if $(filter 1,$(QW_FOLD)),qwen-shared,qwen-fast)
# Cargo resolves feature dependencies for Rust. Mirror the ones that
# affect the ARM / QPU ABI here, including Jobs.panel and Jobs.bank.
QW_COMMA := ,
QW_KEYS := $(subst $(QW_COMMA), ,$(QW_FEATURES))
# Optional FFN-only fetch schedules. No change to the default QW41 path.
ifneq ($(filter qwen-row-linear,$(QW_KEYS)),)
ifneq ($(QW_FETCH),linear)
$(error qwen-row-linear requires QW_FETCH=linear)
endif
QW_KEYS += qwen-row192
else ifeq ($(QW_FETCH),linear)
$(error QW_FETCH=linear requires qwen-row-linear)
endif
ifneq ($(filter qwen-row-up,$(QW_KEYS)),)
QW_KEYS += qwen-row192
QW_FLAGS += -DQWEN_ROW_UP
endif
ifneq ($(strip $(QW_EDGE)),)
ifneq ($(QW_EDGE),2)
$(error Only QW_EDGE=2 is supported)
endif
ifeq ($(filter qwen-row192 qwen-overlap-ff,$(QW_KEYS)),)
$(error QW_EDGE=2 requires qwen-row192 or qwen-overlap-ff)
endif
ifneq ($(strip $(filter qwen-factors qwen-pack% qwen-imul qwen-five% qwen-split% qwen-short% qwen-half qwen-depth3 qwen-ff% qwen-paired-ff qwen-low qwen-l1 qwen-two,$(QW_KEYS)) $(QW_END)),)
$(error QW_EDGE=2 requires raw FFN tails)
endif
QW_FLAGS += -DQWEN_EDGE2
endif
ifneq ($(strip $(QW_FETCH)),)
ifeq ($(filter qwen-row192,$(QW_KEYS)),)
$(error QW_FETCH requires qwen-row192)
endif
ifneq ($(words $(QW_FETCH)),1)
$(error QW_FETCH accepts exactly one schedule)
endif
ifeq ($(filter hoist even ring6 ring8 mixed byte ahead tile roll oct linear,$(QW_FETCH)),)
$(error QW_FETCH must be hoist, even, ring6, ring8, mixed, byte, ahead, tile, roll, oct or linear)
endif
QW_FLAGS += -DQWEN_FETCH_$(QW_FETCH)
endif
ifneq ($(filter qwen-row-spill,$(QW_KEYS)),)
ifneq ($(QW_ROW):$(QW_LATCH):$(QW_EDGE):$(QW_SETUP):$(QW_READ),2:octave:2:3:2)
$(error qwen-row-spill requires the paired octave, edge2 and read2 schedules)
endif
ifneq ($(strip $(filter qwen-row-wide qwen-row-up qwen-ping qwen-row192,$(QW_KEYS))),)
$(error qwen-row-spill requires a 768-row down panel and a single DMA output bank)
endif
QW_KEYS += qwen-row-stage
QW_FLAGS += -DQWEN_SPILL
ifeq ($(QW_SPILL8),1)
QW_FLAGS += -DQWEN_SPILL8
endif
endif
ifneq ($(filter qwen-row-wide,$(QW_KEYS)),)
ifneq ($(QW_LATCH),octave)
$(error qwen-row-wide requires QW_LATCH=octave)
endif
QW_KEYS += qwen-row-stage
QW_FLAGS += -DQWEN_ROW_WIDE
endif
ifneq ($(filter qwen-stripe-one qwen-stripe-two qwen-stripe-pair,$(QW_KEYS)),)
ifneq ($(words $(filter qwen-stripe-one qwen-stripe-two,$(sort $(QW_KEYS)))),1)
$(error Select qwen-stripe-one or qwen-stripe-two)
endif
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error A stripe order requires the wide FFN layout)
endif
ifneq ($(QW_ORDER),0)
$(error A local stripe order cannot be combined with a global permutation)
endif
QW_FLAGS += -DQWEN_STRIPE=$(if $(filter qwen-stripe-one,$(QW_KEYS)),1,2)
ifneq ($(filter qwen-stripe-pair,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_STRIPE_PAIR
endif
endif
ifneq ($(strip $(QW_LATCH)),)
ifeq ($(filter qwen-row qwen-row-stage,$(QW_KEYS)),)
$(error QW_LATCH requires qwen-row or qwen-row-stage)
endif
ifneq ($(strip $(filter qwen-row192,$(QW_KEYS)) $(QW_LINE)),)
$(error QW_LATCH requires the original 768-row panels)
endif
ifneq ($(words $(QW_LATCH)),1)
$(error QW_LATCH accepts exactly one schedule)
endif
ifeq ($(filter fuse fold penta braid warm octave,$(QW_LATCH)),)
$(error QW_LATCH must be fuse, fold, penta, braid, warm or octave)
endif
ifneq ($(filter warm octave,$(QW_LATCH)),)
ifneq ($(QW_ROW):$(QW_SETUP),2:3)
$(error QW_LATCH=$(QW_LATCH) requires QW_ROW=2 QW_SETUP=3)
endif
endif
ifeq ($(QW_LATCH),penta)
ifneq ($(filter qwen-row-stage,$(QW_KEYS)),)
$(error QW_LATCH=penta uses raw inputs, incompatible with qwen-row-stage)
endif
endif
QW_FLAGS += -DQWEN_LATCH_$(QW_LATCH)
endif
ifneq ($(filter qwen-row-stage,$(QW_KEYS)),)
ifeq ($(strip $(QW_LATCH)),)
ifneq ($(QW_ROW):$(QW_SETUP),3:3)
$(error qwen-row-stage requires QW_ROW=3 QW_SETUP=3)
endif
else ifneq ($(QW_SETUP),3)
$(error Staged QW_LATCH requires QW_SETUP=3)
endif
QW_KEYS += qwen-row
QW_FLAGS += -DQWEN_ROW_STAGE
endif
ifneq ($(filter qwen-row192,$(QW_KEYS)),)
ifneq ($(QW_ROW):$(QW_LINE):$(QW_SETUP),3:2:3)
$(error qwen-row192 requires QW_ROW=3 QW_LINE=2 QW_SETUP=3)
endif
QW_KEYS += qwen-row
QW_FLAGS += -DQWEN_ROW192
endif
ifneq ($(filter qwen-row,$(QW_KEYS)),)
ifneq ($(strip $(filter qwen-zip qwen-factors qwen-ping qwen-stage-ff qwen-five% qwen-imul qwen-pack% qwen-signed qwen-low qwen-l1 qwen-limit qwen-split% qwen-short% qwen-paired-ff qwen-ff% qwen-three qwen-six qwen-depth3,$(QW_KEYS)) $(QW_EIGHT) $(QW_DUO) $(QW_CHANNEL) $(QW_END)),)
$(error qwen-row requires the original 4-slot FFN panel and raw tails)
endif
ifeq ($(filter 1 2 3,$(QW_ROW)),)
$(error qwen-row requires QW_ROW=1 (single), 2 (pair), or 3 (both))
endif
QW_FLAGS += -DQWEN_ROW=$(QW_ROW) -DQWEN_STREAM
ifeq ($(QW_LINE),2)
QW_FLAGS += -DQWEN_RUN
else ifeq ($(QW_LINE),1)
QW_FLAGS += -DQWEN_LINE
endif
QW_KEYS += qwen-rank qwen-overlap-ff qwen-vgate
endif
ifneq ($(filter qwen-zip,$(QW_KEYS)),)
ifneq ($(strip $(filter qwen-factors qwen-ping qwen-stage-ff qwen-five qwen-five-mixed qwen-imul qwen-pack% qwen-signed qwen-low qwen-l1 qwen-limit qwen-split% qwen-short% qwen-paired-ff qwen-ff%,$(QW_KEYS)) $(QW_EIGHT) $(QW_DUO) $(QW_CHANNEL)),)
$(error qwen-zip requires ordinary four-slot panels)
endif
QW_FLAGS += -DQWEN_ZIP
QW_KEYS += qwen-rank qwen-overlap-ff
endif
ifneq ($(filter qwen-factors,$(QW_KEYS)),)
ifneq ($(filter 2 3,$(QW_SETUP)),)
QW_FLAGS += -DQWEN_FACTORS
QW_KEYS += qwen-rank qwen-overlap-ff
else
$(error qwen-factors requires short panel uniforms)
endif
endif
ifneq ($(filter qwen-signed qwen-limit qwen-l1,$(QW_KEYS)),)
QW_KEYS += qwen-pack-vfp
QW_FLAGS += -DQWEN_SIGNED
endif
ifneq ($(filter qwen-pack-up qwen-low,$(QW_KEYS)),)
QW_KEYS += qwen-pack-vfp
QW_FLAGS += -DQWEN_PACK_UP
endif
ifneq ($(filter qwen-pack-down,$(QW_KEYS)),)
QW_KEYS += qwen-pack-vfp
QW_FLAGS += -DQWEN_PACK_DOWN
endif
ifneq ($(filter qwen-pack-vfp,$(QW_KEYS)),)
QW_KEYS += qwen-packed8
endif
ifneq ($(filter qwen-packed8,$(QW_KEYS)),)
QW_KEYS += qwen-imul qwen-overlap-ff qwen-rank
QW_FLAGS += -DQWEN_PACKED8 -DQWEN_STREAM
endif
ifneq ($(filter qwen-imul,$(QW_KEYS)),)
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_IMUL
endif
ifneq ($(filter qwen-depth3 qwen-try3,$(QW_KEYS)),)
QW_KEYS += qwen-overlap-ff qwen-route qwen-join qwen-online qwen-screen qwen-plane
QW_FLAGS += -DQWEN_DEPTH3 -DQWEN_STREAM -DQWEN_BURST
endif
ifneq ($(filter qwen-short qwen-short2,$(QW_KEYS)),)
QW_KEYS += qwen-split
QW_FLAGS += -DQWEN_SHORT
endif
ifneq ($(filter qwen-split-o,$(QW_KEYS)),)
QW_KEYS += qwen-plane-o qwen-split
endif
ifneq ($(filter qwen-split,$(QW_KEYS)),)
ifneq ($(filter qwen-five qwen-five-mixed qwen-packed8 qwen-half qwen-bank qwen-center qwen-two,$(QW_KEYS)),)
$(error qwen-split requires a raw 768-row panel followed by two native 64-row strips)
endif
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_SPLIT -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-plane-qkv qwen-plane-o,$(QW_KEYS)),)
QW_KEYS += qwen-plane qwen-online
endif
ifneq ($(filter qwen-ff1 qwen-ff2 qwen-ff3,$(QW_KEYS)),)
QW_KEYS += qwen-paired-ff
endif
ifneq ($(filter qwen-panel-256 qwen-panel-reg,$(QW_KEYS)),)
ifneq ($(words $(filter qwen-panel-256 qwen-panel-reg,$(QW_KEYS))),1)
$(error Pick one method for staging each up panel)
endif
QW_KEYS += qwen-cascade qwen-feed-tile
QW_FLAGS += -DQWEN_PANEL=$(if $(filter qwen-panel-reg,$(QW_KEYS)),8,256)
endif
ifneq ($(filter qwen-cascade,$(QW_KEYS)),)
ifneq ($(filter qwen-peel-copy qwen-peel-long qwen-widths,$(QW_KEYS)),)
$(error Four-panel gate/up needs the original gate cut and both output banks)
endif
QW_KEYS += qwen-peel qwen-early-mul
QW_FLAGS += -DQWEN_CASCADE
endif
ifneq ($(filter qwen-peel%,$(QW_KEYS)),)
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Partial gate needs the 1536-row panel layout)
endif
ifneq ($(strip $(filter qwen-receive-single qwen-receive-pair qwen-chain% qwen-row-spill qwen-phases qwen-paired-ff qwen-depth3 qwen-zip,$(QW_KEYS))),)
$(error Partial gate needs disjoint result banks without phase counters)
endif
QW_KEYS += qwen-stage-ff qwen-gate-run
endif
ifneq ($(filter qwen-receive-single qwen-receive-pair,$(QW_KEYS)),)
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Width-specific gate collection needs the wide QW41 panel)
endif
ifneq ($(strip $(filter qwen-chain-down qwen-chain-gate qwen-row-spill qwen-phases qwen-paired-ff,$(QW_KEYS))),)
$(error Width-specific gate collection needs two disjoint output banks)
endif
QW_KEYS += qwen-stage-ff qwen-gate-run
endif
ifneq ($(filter qwen-stage-ff,$(QW_KEYS)),)
QW_KEYS += qwen-ping qwen-overlap-ff
endif
ifneq ($(filter qwen-overlap-ff,$(QW_KEYS)),)
QW_KEYS += qwen-cross
endif
ifneq ($(filter qwen-paired-ff,$(QW_KEYS)),)
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_TWIN -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-three,$(QW_KEYS)),)
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_THREE -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-cross,$(QW_KEYS)),)
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_CROSS -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-turn,$(QW_KEYS)),)
QW_KEYS += qwen-online
endif
ifneq ($(filter qwen-recall,$(QW_KEYS)),)
QW_KEYS += qwen-recheck
endif
ifneq ($(filter qwen-recheck,$(QW_KEYS)),)
QW_KEYS += qwen-rescue
endif
ifneq ($(filter qwen-fitted,$(QW_KEYS)),)
QW_KEYS += qwen-map
endif
ifneq ($(filter qwen-route,$(QW_KEYS)),)
QW_KEYS += qwen-guide
endif
ifneq ($(filter qwen-five-mixed,$(QW_KEYS)),)
QW_KEYS += qwen-five
QW_FLAGS += -DQWEN_MIXED_FIVE -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-five,$(QW_KEYS)),)
QW_KEYS += qwen-plane
QW_FLAGS += -DQWEN_FIVE
endif
QW_GUIDES := qwen-map qwen-project qwen-rescue qwen-rank qwen-guide qwen-join qwen-ping qwen-cap256 qwen-cap512 qwen-cap1024 qwen-eager qwen-copy qwen-adjust qwen-mid qwen-mix qwen-hot qwen-screen qwen-guard
QW_HIWIDE := $(QW_GUIDES) qwen-two qwen-online qwen-partial qwen-plane qwen-six qwen-weave qwen-bank qwen-scan
ifneq ($(filter qwen-ping,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PING
endif
ifneq ($(filter qwen-two,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_TWO
endif
ifeq ($(QW_SHARE_KV),1)
ifeq ($(filter qwen-online,$(QW_KEYS)),)
$(error QW_SHARE_KV=1 requires qwen-online or qwen-turn)
endif
ifneq ($(filter qwen-partial,$(QW_KEYS)),)
$(error QW_SHARE_KV=1 does not support qwen-partial)
endif
endif
ifneq ($(filter qwen-partial,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PARTIAL
endif
ifneq ($(filter qwen-online qwen-partial,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_ONLINE
endif
ifneq ($(filter qwen-six qwen-plane-qkv,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_SIX -DQWEN_FLOW -DQWEN_STREAM
endif
ifneq ($(filter qwen-map,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_MAP
endif
ifneq ($(filter qwen-map qwen-project qwen-rescue,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_RESCUE
endif
ifneq ($(filter qwen-map qwen-project qwen-rescue qwen-rank,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_RANK -DQWEN_FLOW -DQWEN_STREAM -DQWEN_FOUR
endif
ifneq ($(filter qwen-plane qwen-six qwen-rank qwen-map qwen-project qwen-rescue,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PLANE
endif
ifneq ($(filter qwen-bank,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_BANK
endif
ifneq ($(filter qwen-scan qwen-bank qwen-weave,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_SCAN
endif
ifneq ($(filter qwen-hi $(QW_HIWIDE),$(QW_KEYS)),)
QW_FLAGS += -DQWEN_HI
endif
ifneq ($(filter qwen-center,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_CENTER
endif
ifneq ($(filter qwen-half,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_HALF
endif
ifneq ($(filter qwen-half qwen-wide qwen-wide-head qwen-twin $(QW_HIWIDE),$(QW_KEYS)),)
QW_FLAGS += -DQWEN_WIDE
endif
ifneq ($(filter qwen-fill-arm,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_FILL_ARM
endif
ifneq ($(filter qwen-early-mul qwen-vgate qwen-gate-run qwen-fast qwen-fill-arm -DQWEN_HI -DQWEN_CENTER -DQWEN_WIDE,$(QW_KEYS) $(QW_FLAGS)),)
QW_FLAGS += -DQWEN_FAST
endif
ifneq ($(filter qwen-phases,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PHASES
endif
ifneq ($(filter qwen-read-rank qwen-read-picked,$(QW_KEYS)),)
ifneq ($(QW_READ),2)
$(error Coherent vocabulary reads require the QW41 read2 path)
endif
ifeq ($(filter qwen-rescue,$(QW_KEYS)),)
$(error Vocabulary reads require the resident QW41 search)
endif
ifneq ($(filter qwen-read-rank,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_READ_RANK
endif
ifneq ($(filter qwen-read-picked,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_READ_PICKED
endif
endif
QW_CLUSTER := $(sort $(filter qwen-cluster%,$(QW_KEYS)))
ifneq ($(QW_CLUSTER),)
ifneq ($(words $(QW_CLUSTER)),1)
$(error Select one cluster width)
endif
ifeq ($(filter qwen-cluster1 qwen-cluster2 qwen-cluster3 qwen-cluster4 qwen-cluster6 qwen-cluster12,$(QW_CLUSTER)),)
$(error Cluster width must divide twelve)
endif
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Clustered weights require the explicit 1536-row layout)
endif
ifneq ($(QW_ROW):$(QW_LATCH):$(QW_EDGE):$(QW_READ):$(QW_SUFFIX_READ):$(QW_SETUP),2:octave:2:2:3:3)
$(error Clustered weights require the paired staged QW41 path)
endif
ifneq ($(filter qwen-chain-gate qwen-condense qwen-alternate qwen-halves qwen-paired-ff qwen-row-up qwen-row192 qwen-depth3,$(QW_KEYS)),)
$(error This gate and up schedule requires 768-byte steps)
endif
QW_FLAGS += -DQWEN_CLUSTER=$(patsubst qwen-cluster%,%,$(QW_CLUSTER))
endif
QW_PAIR_SCHEDULE := $(sort $(filter qwen-alternate2 qwen-halves2 qwen-warm-wide qwen-warm-line,$(QW_KEYS)))
ifneq ($(QW_PAIR_SCHEDULE),)
ifneq ($(words $(QW_PAIR_SCHEDULE)),1)
$(error Choose one paired FFN stream schedule)
endif
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Paired streams require a wide FFN layout)
endif
ifneq ($(filter qwen-chain-gate qwen-cluster%,$(QW_KEYS)),)
$(error Paired streams require a conventional gate and up layout)
endif
ifneq ($(filter qwen-warm-%,$(QW_PAIR_SCHEDULE)),)
QW_FLAGS += -DQWEN_WARM_SPAN=$(if $(filter qwen-warm-wide,$(QW_KEYS)),16,1)
else
QW_FLAGS += -DQWEN_DUPLEX_PAIR=$(if $(filter qwen-alternate2,$(QW_KEYS)),1,4)
endif
endif
ifneq ($(filter qwen-warm-down,$(QW_KEYS)),)
ifneq ($(filter qwen-prefix% qwen-chain-down qwen-fold-o qwen-row192 qwen-row-up qwen-row-spill,$(QW_KEYS)),)
$(error The input hint for down uses a full paired 768-row panel)
endif
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Down hints require a wide QW41 layout)
endif
QW_FLAGS += -DQWEN_WARM_DOWN
endif
QW_SINGLE_SCHEDULE := $(sort $(filter qwen-condense qwen-alternate qwen-halves,$(QW_KEYS)))
QW_PREPARED_DUAL := $(sort $(filter qwen-dual1 qwen-dual4,$(QW_KEYS)))
ifneq ($(QW_PREPARED_DUAL),)
ifneq ($(words $(QW_PREPARED_DUAL)):$(QW_SINGLE_SCHEDULE),1:qwen-condense)
$(error Select one prepared single-position TMU schedule and qwen-condense)
endif
QW_FLAGS += -DQWEN_PREPARED_DUAL=$(if $(filter qwen-dual1,$(QW_KEYS)),1,4)
endif
ifneq ($(QW_SINGLE_SCHEDULE),)
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error $(QW_SINGLE_SCHEDULE) requires the wide FFN layout)
endif
ifneq ($(words $(QW_SINGLE_SCHEDULE)),1)
$(error Choose one single-position FFN input schedule)
endif
ifeq ($(QW_SINGLE_SCHEDULE),qwen-condense)
QW_FLAGS += -DQWEN_CONDENSE
else ifeq ($(QW_SINGLE_SCHEDULE),qwen-alternate)
QW_FLAGS += -DQWEN_DUPLEX=1
else
QW_FLAGS += -DQWEN_DUPLEX=4
endif
endif
ifneq ($(filter qwen-fold-o qwen-fold-qkv,$(QW_KEYS)),)
ifneq ($(QW_ROW):$(QW_LATCH):$(QW_SETUP):$(QW_LOOP):$(QW_ISSUE),2:octave:3:1:2)
$(error Paired QKV/O needs the two-position octave row path)
endif
ifneq ($(words $(filter qwen-row-wide qwen-plane-qkv qwen-plane-o,$(sort $(QW_KEYS)))),3)
$(error Paired QKV/O requires qwen-row-wide qwen-plane-qkv qwen-plane-o)
endif
ifneq ($(filter qwen-fold-qkv,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_FOLD_QKV
endif
ifneq ($(filter qwen-fold-o,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_FOLD_O
endif
endif
QW_ATTN_ORDER := $(sort $(filter qwen-order1 qwen-order2 qwen-order3,$(QW_KEYS)))
ifneq ($(QW_ATTN_ORDER),)
ifneq ($(words $(QW_ATTN_ORDER)),1)
$(error Choose one order for paired attention)
endif
ifeq ($(and $(filter qwen-stable-duo,$(QW_KEYS)),$(filter qwen-rotate,$(QW_KEYS))),)
$(error Paired attention order requires explicit qwen-stable-duo and qwen-rotate)
endif
QW_FLAGS += -DQWEN_ATTN_ORDER=$(patsubst qwen-order%,%,$(QW_ATTN_ORDER))
endif
QW_ATTN_FAN := $(sort $(filter qwen-fan10 qwen-fan12,$(QW_KEYS)))
ifneq ($(QW_ATTN_FAN),)
ifneq ($(words $(QW_ATTN_FAN)),1)
$(error Choose one worker count for single attention)
endif
ifeq ($(and $(filter qwen-stable-duo,$(QW_KEYS)),$(filter qwen-rotate,$(QW_KEYS))),)
$(error Single attention fan-out requires explicit qwen-stable-duo and qwen-rotate)
endif
QW_FLAGS += -DQWEN_ATTN_FAN=$(patsubst qwen-fan%,%,$(QW_ATTN_FAN))
endif
ifneq ($(filter qwen-kv-pair qwen-kv-burst,$(QW_KEYS)),)
QW_KEYS += qwen-stable-duo qwen-rotate qwen-cover
ifneq ($(filter qwen-kv-burst,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_KV_BURST
else
QW_FLAGS += -DQWEN_KV_PAIR
endif
endif
ifneq ($(filter qwen-stable-duo qwen-stable-trio qwen-rotate qwen-cover,$(QW_KEYS)),)
ifneq ($(QW_SHARE_KV):$(QW_TRIO),1:1)
$(error Attention fast path requires QW_SHARE_KV=1 QW_TRIO=1)
endif
ifneq ($(filter qwen-cover,$(QW_KEYS)),)
ifneq ($(filter qwen-rotate,$(QW_KEYS)),$(if $(filter qwen-stable-duo,$(QW_KEYS)),qwen-rotate,))
$(error The four-request variants use qwen-rotate and qwen-stable-duo together)
endif
QW_FLAGS += -DQWEN_COVER
endif
ifneq ($(filter qwen-rotate,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_ROTATE
ifneq ($(filter qwen-stable-trio,$(QW_KEYS)),)
$(error Use qwen-stable-duo when combining qwen-rotate with a maximum shortcut)
endif
endif
ifneq ($(filter qwen-stable-trio,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_STABLE_TRIO
endif
ifneq ($(filter qwen-stable-duo,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_STABLE_DUO
endif
endif
ifneq ($(filter qwen-lex-words qwen-lex-tile,$(QW_KEYS)),)
ifeq ($(filter qwen-lex,$(QW_KEYS)),)
$(error The QW41 lexical conversion needs qwen-lex on both the CPU and GPU)
endif
endif
ifneq ($(filter qwen-lex,$(QW_KEYS)),)
ifneq ($(QW_FLOW):$(QW_ISSUE):$(QW_ROW):$(QW_SETUP):$(QW_BURST),1:2:2:3:1)
$(error qwen-lex requires the wide QW41 decode and prefill paths)
endif
ifneq ($(filter qwen-row-wide,$(QW_KEYS)),qwen-row-wide)
$(error qwen-lex needs qwen-row-wide)
endif
QW_FLAGS += -DQWEN_LEX
endif
ifneq ($(filter qwen-fringe,$(QW_KEYS)),)
ifneq ($(QW_EDGE):$(QW_ROW):$(QW_SETUP),2:2:3)
$(error Single edge needs a wide QW41 panel, raw single down and edge2)
endif
QW_FLAGS += -DQWEN_FRINGE
endif
ifneq ($(filter qwen-raw-head,$(QW_KEYS)),)
ifneq ($(QW_EDGE):$(QW_BURST),2:1)
$(error Raw QW41 paired head requires QW_EDGE=2 and QW_BURST=1)
endif
QW_FLAGS += -DQWEN_RAW_HEAD
endif
ifneq ($(filter qwen-clean-only,$(QW_KEYS)),)
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error qwen-clean-only needs the QW41 wide panel path)
endif
QW_FLAGS += -DQWEN_CLEAN_ONLY
endif
ifneq ($(filter qwen-add-%,$(QW_KEYS)),)
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Residual addition requires the QW41 wide panels)
endif
ifeq ($(filter qwen-plane-o,$(QW_KEYS)),)
$(error Residual addition expects a planar O projection)
endif
endif
ifneq ($(filter qwen-direct-o qwen-direct-o-pld,$(QW_KEYS)),)
ifeq ($(and $(filter qwen-borrow-one,$(QW_KEYS)),$(filter qwen-plane-o,$(QW_KEYS))),)
$(error Direct O needs explicit qwen-borrow-one and qwen-plane-o)
endif
# qwen-add-o acts on the completed GPU output, including direct paired O.
ifneq ($(filter qwen-fold-o qwen-partial qwen-two qwen-packed8,$(QW_KEYS)),)
$(error Direct O requires the unmodified paired O programs and unsplit attention)
endif
QW_FLAGS += -DQWEN_DIRECT_O
endif
ifneq ($(filter qwen-borrow-one qwen-prefetch-pair qwen-lines qwen-feed qwen-feed-tile,$(QW_KEYS)),)
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Input staging experiments need qwen-row-wide)
endif
ifneq ($(QW_ROW):$(QW_SETUP),2:3)
$(error Input staging experiments require QW_ROW=2 QW_SETUP=3)
endif
ifneq ($(filter qwen-borrow-one,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_BORROW_ONE
endif
ifneq ($(filter qwen-lines,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_LINES
else ifneq ($(filter qwen-prefetch-pair,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_PREFETCH_PAIR
endif
ifneq ($(filter qwen-feed qwen-feed-tile,$(QW_KEYS)),)
ifneq ($(filter qwen-row-up qwen-row-spill qwen-chain-gate qwen-chain-down qwen-zip qwen-paired-ff,$(QW_KEYS)),)
$(error FFN feed needs separate wide gate and up projections, then staged down)
endif
QW_FLAGS += -DQWEN_FEED
ifneq ($(filter qwen-feed-tile,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_FEED_TILE
endif
endif
endif
QW_EDGE_HINT := $(sort $(filter qwen-hint32 qwen-hint64,$(QW_KEYS)))
ifneq ($(QW_EDGE_HINT),)
ifneq ($(words $(QW_EDGE_HINT)),1)
$(error Select one size for a down input hint)
endif
ifneq ($(QW_ROW):$(QW_EDGE):$(QW_SETUP),2:2:3)
$(error Down hints require the two-position edge2 path)
endif
ifneq ($(filter qwen-prefix% qwen-chain-down qwen-row-spill,$(QW_KEYS)),)
$(error Down hints need the original standalone suffix job)
endif
QW_FLAGS += -DQWEN_EDGE_HINT=$(patsubst qwen-hint%,%,$(QW_EDGE_HINT))
endif
QW_PREFIX := $(filter qwen-prefix%,$(QW_KEYS))
ifneq ($(QW_PREFIX),)
ifneq ($(words $(QW_PREFIX)),1)
$(error Specify just one QW41 prefix length)
endif
ifeq ($(filter $(addprefix qwen-prefix,8 12 16 18 20 22 24 28),$(QW_PREFIX)),)
$(error Unsupported prefix length)
endif
ifneq ($(filter qwen-chain-down qwen-chain-gate qwen-row-up qwen-zip,$(QW_KEYS)),)
$(error Prefix down requires separate staged gate, up and raw input)
endif
QW_FLAGS += -DQWEN_PREFIX=$(patsubst qwen-prefix%,%,$(QW_PREFIX))
endif
ifneq ($(filter qwen-ahead8,$(QW_KEYS)),)
ifneq ($(QW_ROW):$(QW_FLOW):$(QW_ISSUE):$(QW_LATCH),2:1:2:octave)
$(error The eight-read single down requires raw flow1 and a paired row schedule)
endif
ifneq ($(filter qwen-solo% qwen-row-spill qwen-row-up qwen-row192 qwen-zip,$(QW_KEYS)),)
$(error The eight-read single down needs the unmodified four-slot down panel)
endif
QW_FLAGS += -DQWEN_AHEAD8
endif
QW_SOLO := $(sort $(filter qwen-solo%,$(QW_KEYS)))
ifneq ($(QW_SOLO),)
ifneq ($(words $(QW_SOLO)),1)
$(error Specify just one prefix length for a single down)
endif
ifeq ($(filter qwen-solo12 qwen-solo20 qwen-solo28,$(QW_SOLO)),)
$(error Unsupported single prefix length)
endif
ifneq ($(filter qwen-chain-down qwen-chain-gate qwen-row-up qwen-zip qwen-row-spill,$(QW_KEYS)),)
$(error Single prefix cannot use another down schedule)
endif
ifeq ($(filter qwen-borrow-one,$(QW_KEYS)),)
$(error Single prefix expects explicit qwen-borrow-one)
endif
QW_FLAGS += -DQWEN_SOLO=$(patsubst qwen-solo%,%,$(QW_SOLO))
endif
ifneq ($(filter qwen-chain-down qwen-chain-gate qwen-prefix% qwen-solo%,$(QW_KEYS)),)
ifneq ($(QW_ROW):$(QW_LATCH):$(QW_EDGE):$(QW_READ):$(QW_SUFFIX_READ):$(QW_SETUP),2:octave:2:2:3:3)
$(error Qwen chained projections require the 2-position span/edge2 layout)
endif
ifeq ($(filter qwen-row-wide,$(QW_KEYS)),)
$(error Qwen chained projections require explicit qwen-row-wide)
endif
ifneq ($(filter qwen-row-spill qwen-phases qwen-paired-ff,$(QW_KEYS)),)
$(error Incompatible buffer or timing layout for chained projections)
endif
ifneq ($(filter qwen-ping qwen-stage-ff,$(QW_KEYS)),)
ifeq ($(filter qwen-cascade,$(QW_KEYS)),)
$(error Only the completed four-panel handoff supports banked results before prefix down)
endif
endif
ifneq ($(filter qwen-chain-down,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_CHAIN_DOWN
endif
ifneq ($(filter qwen-chain-gate,$(QW_KEYS)),)
QW_FLAGS += -DQWEN_CHAIN_GATE
endif
endif
ifneq ($(filter qwen-bus,$(QW_KEYS)),)
ifeq ($(filter qwen-widths,$(QW_KEYS)),)
$(error Explicitly enable qwen-widths for the memory contention probe)
endif
QW_FLAGS += -DQWEN_BUS
endif
ifneq ($(filter qwen-counters qwen-shapes qwen-widths qwen-scan qwen-bank,$(QW_KEYS)),)
QW_FLAGS += -DSARA_STRIDE_PROBE
endif
QW_FLAGS := $(sort $(QW_FLAGS))
QW_HAL := -DSARA_INPUT_REUSE $(if $(filter 1,$(QW_FOLD)),-DSARA_FOLD_TMU) -DSARA_QPU -DSARA_PITCH -DSARA_EP0 -DSARA_DIRECT -DSARA_PAIR_Q4 -DSARA_QUAD_Q4 -DSARA_QUAD_MIN=9 -DSARA_TMU_AHEAD
.PHONY: qwen-zero qwen-test qwen-kernel qwen-compare qwen-refine qwen-fetch
qwen-fetch: build/qwenpack
	$< -variant fetch

build/qwenpack: go.mod go.sum $(filter-out %_test.go,$(wildcard cmd/qwenpack/*.go internal/qwen/*.go))
	mkdir -p build
	go build -buildvcs=false -o $@ ./cmd/qwenpack

qwen-compare: build/qwenpack
	$< -variant compare

qwen-refine: build/qwenpack
	$< -variant refine

$(QW)/assets/index.rs: build/qwenpack $(QW_SRC)/model.safetensors $(QW_SRC)/tokenizer.json
	$< -variant C -out "$(QW)"

QW_ASSETS := $(addprefix $(QW)/assets/,bytes.bin kinds.bin merges.bin offsets.bin rope.bin vocab.bin) $(QW)/boot/model.sfm
ifneq ($(filter-out $(wildcard $(QW_ASSETS)),$(QW_ASSETS)),)
.PHONY: qwen-repair
$(QW)/assets/index.rs: qwen-repair
endif
qwen-kernel: $(QW)/assets/index.rs
	SARA_ASSETS="$(abspath $(QW))/assets" RUSTFLAGS="-C target-cpu=arm1176jzf-s" cargo +$(SZ_TOOLCHAIN) build --locked \
	  -Zbuild-std=core -Zbuild-std-features=compiler-builtins-mem --target $(SZ_TARGET) \
	  --manifest-path $(SZ_SRC)/Cargo.toml --release --features $(QW_FEATURES) --target-dir $(QW)/target
	clang $(ARM) $(QW_FLAGS) -c start.S -o $(QW)/start.o
	clang $(ARM) $(QW_FLAGS) -c cache.S -o $(QW)/cache.o
	clang $(ARM) $(QW_FLAGS) $(QW_HAL) -O3 -ffreestanding -Wall -Wextra -Werror -Wno-unused-function -c $(SZ_SRC)/hal.c -o $(QW)/hal.o
	$(LD_LLD) --gc-sections --defsym=__model_start=$(SZ_ADDR) -T link.ld -Map=$(QW)/kernel.map \
	  $(QW)/start.o $(QW)/cache.o $(QW)/hal.o $(QW)/target/$(SZ_TARGET)/release/libsarashina_zero.a -o $(QW)/kernel.elf
	llvm-objcopy -O binary $(QW)/kernel.elf $(QW)/boot/kernel.img
	llvm-size $(QW)/kernel.elf
	test "$$(wc -c <$(QW)/boot/kernel.img)" -le 8388608

qwen-zero: qwen-kernel $(PILLM)

qwen-test: qwen-zero
	SARA_ASSETS="$(abspath $(QW))/assets" cargo test --locked --features $(QW_FEATURES) --manifest-path $(SZ_SRC)/Cargo.toml --target-dir $(QW)/target
	go test -buildvcs=false ./internal/qwen ./cmd/qwenpack ./cmd/pillm

.PHONY: qwen-sim-test qwen-tuned-sim-test
qwen-sim-test: qwen-zero
	QWEN_SIM_TEST=1 go test -buildvcs=false -timeout 10m -count=1 -v -run '^TestQwenSim$$' ./cmd/pillm
qwen-tuned-sim-test: qwen-trio-tuned
	QWEN_SIM_TEST=tuned go test -buildvcs=false -timeout 14m -count=1 -v -run '^TestQwenSim$$' ./cmd/pillm

# These are independent RAM-only images. Keep the ordinary kernel and
# model untouched. The trained proposal is used only for greedy decode.
QW_STUDY := experiments/2026-12-25-qwen-10tps
QW_SPEC := qwen-ping,qwen-clock,qwen-adjust,qwen-cap256
QW_COMPUTE := $(QW_SPEC),qwen-online,qwen-plane
QW_TUNE := QW_BRANCH=1 QW_BURST=1
QW_PANEL := $(QW_TUNE) QW_STREAM=4 QW_PIPE=1 QW_FLOW=1
QW_SEARCH := qwen-join,qwen-online,qwen-clock,qwen-plane,qwen-adjust,qwen-rank,qwen-rescue,qwen-map,qwen-fitted,qwen-route,qwen-turn,qwen-recheck,qwen-cap512,qwen-screen,qwen-guard
QW_OVERLAP := $(QW_SEARCH),qwen-overlap-ff,qwen-vgate,qwen-early-mul
QW_PIPELINE := $(QW_PANEL) QW_SHARE_KV=1 QW_TRIO=1 QW_ISSUE=2 QW_SETUP=3
QW_EXPERIMENTS := qwen-strict qwen-full qwen-speed qwen-search qwen-trio qwen-trio-overlap qwen-trio-stream qwen-trio-ffn qwen-trio-ffn-span qwen-trio-penalty qwen-trio-tuned qwen-recall qwen-trio-recall
.PHONY: $(QW_EXPERIMENTS)
qwen-trio: QW_PRESET := QW_FEATURES=$(QW_SEARCH) $(QW_PANEL) QW_SHARE_KV=1 QW_TRIO=1
# Development measurements and accuracy comparisons are in the 15 t/s study.
qwen-trio-overlap: QW_PRESET := QW_FEATURES=$(QW_OVERLAP) $(QW_PIPELINE)
qwen-trio-stream: QW_PRESET := QW_FEATURES=$(QW_OVERLAP),qwen-plane-qkv,qwen-plane-o $(QW_PIPELINE) QW_LOOP=1 QW_READ=2
# Exact FFN arithmetic. See the development set and limitations in the FFN study.
QW_FFN := $(QW_OVERLAP),qwen-plane-qkv,qwen-plane-o,qwen-gate-run,qwen-row,qwen-row-stage
QW_FFN_FLAGS := $(QW_PIPELINE) QW_LOOP=1 QW_READ=2 QW_EDGE=2 QW_ROW=2 QW_LATCH=octave
qwen-trio-ffn: QW_PRESET := QW_FEATURES=$(QW_FFN) $(QW_FFN_FLAGS)
qwen-trio-ffn-span: QW_PRESET := QW_FEATURES=$(QW_FFN),qwen-row-wide $(QW_FFN_FLAGS) QW_SUFFIX_READ=3
qwen-trio-penalty: QW_PRESET := QW_FEATURES=$(QW_FFN),qwen-row-wide,qwen-penalty $(QW_FFN_FLAGS) QW_SUFFIX_READ=3
# Separate RAM image. Keep the established penalty/control target intact.
QW_TUNED := qwen-borrow-one,qwen-prefetch-pair,qwen-feed-tile,qwen-rotate,qwen-stable-duo,qwen-condense,qwen-ranked,qwen-cascade,qwen-prefix18,qwen-solo12,qwen-lines,qwen-bounded,qwen-mac,qwen-angles,qwen-direct-o,qwen-add-o,qwen-add-down,qwen-lex,qwen-lex-tile,qwen-fill-arm
qwen-trio-tuned: QW_PRESET := QW_FEATURES=$(QW_FFN),qwen-row-wide,qwen-penalty,$(QW_TUNED) $(QW_FFN_FLAGS) QW_SUFFIX_READ=3
qwen-recall: QW_PRESET := QW_FEATURES=$(QW_SEARCH),qwen-recall $(QW_PANEL) QW_SHARE_KV=1
qwen-trio-recall: QW_PRESET := QW_FEATURES=$(QW_SEARCH),qwen-recall $(QW_PANEL) QW_SHARE_KV=1 QW_TRIO=1
qwen-search: QW_PRESET := QW_FEATURES=$(QW_SEARCH) $(QW_PANEL) QW_SHARE_KV=1
qwen-speed: QW_PRESET := QW_FEATURES=$(QW_COMPUTE),qwen-guard $(QW_PANEL)
qwen-full: QW_PRESET := QW_FEATURES=$(QW_COMPUTE) $(QW_PANEL)
qwen-strict: QW_PRESET := QW_FEATURES=$(QW_SPEC) $(QW_TUNE)
$(QW_EXPERIMENTS): $(PILLM) $(QW)/assets/index.rs
	bash $(QW_STUDY)/prepare.sh $@
	$(MAKE) qwen-kernel QW=build/$@ $(QW_PRESET)
