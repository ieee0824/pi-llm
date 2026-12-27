// BCM2835 V3D direct queue, shared with the ARM using physical addresses.
// No outstanding writes to caller memory: the GPU only writes back to
// q_result. All DMA and uniform storage stays allocated after a timeout.
#if defined(QWEN_READ) && QWEN_READ != 2
#error Only the tested 0x8 read alias is supported
#endif
#define QV3D(off) REG(0x20c00000u + (off))
enum { QWorkers = 8, QMaxWorkers = 12, QLimitUs = 4000000, QBatch = 16, QRows = 4096 };
#ifdef QWEN
// A Qwen down projection consumes one contiguous 4864-element row.
// Only the input buffer grows. A job still emits <= 4096 rows.
enum { QCols = 4864, QPitch = 4864, QStride = 4864 };
#else
enum { QCols = QRows, QPitch = 4608, QStride = 4480 };
#endif
#include "qinput.h"
// Matches the Rust side's repr(C) Jobs. Borrowed only by q_submit.
struct QJobs {
  u32 count, bundles[QMaxWorkers];
#ifdef SARA_INPUT_REUSE
  u32 reuse_input;
#ifdef QWEN_PLANE
  u32 panel;
#endif
#endif
#ifdef QWEN_PING
  u32 bank;
#endif
#ifdef QWEN_DIRECT_O
  u32 direct_o;
#endif
};
static const u32 QALIGN q_code[] = {
#include "gemv.inc"
};
#ifdef QWEN_FACTORS
// The 24 down panels are registered only during the model check.
// The table contains no weights and is not part of the USB handoff.
static const u32 QALIGN q_factor1[]={
#include "gemv4qwenfactor1.inc"
};
static const u32 QALIGN q_factor2[]={
#include "gemv4qwenfactor2.inc"
};
static const void *q_fcodes[24], *q_fscale[24];
static u32 q_factive, q_fused;
void hal_q_factors(u32 on) { q_factive=on; q_fused=0; }
u32 hal_q_factor_uses(void) { return q_fused; }
void hal_q_factor_bind(u32 layer,const void *data,const void *table) {
  if(layer<24){q_fcodes[layer]=data; q_fscale[layer]=table;}
}
#endif
#ifdef SARA_DIRECT
#ifdef QWEN_PLANE
#ifdef QWEN_PACKED8
static const u32 QALIGN q_mixed8[]={
#ifdef QWEN_SIGNED
#include "gemv4qwensigned.inc"
#else
#include "gemv4qwenpacked.inc"
#endif
};
static u32 q_mix, q_mix_us, q_mix_n;
void hal_q_mix(u32 enabled) {
  q_mix=enabled;
  if(!enabled) q_mix_us=q_mix_n=0;
}
u32 hal_q_mix_time(void) {return q_mix_us;}
u32 hal_q_mix_calls(void) {return q_mix_n;}
#endif
#ifdef QWEN_DEPTH3
static const u32 QALIGN q_flow3[]={
#include "gemv4qwenflow3.inc"
};
static const u32 QALIGN q_burst3[]={
#include "gemv4qwenburst3.inc"
};
static const u32 QALIGN q_cross3[]={
#include "gemv4qwencross3.inc"
};
#endif
#ifdef QWEN_END
static const u32 QALIGN q_end1[]={
#include "gemv4qwensum.inc"
};
static const u32 QALIGN q_end2[]={
#include "gemv4qwentwo.inc"
};
#endif
#ifdef QWEN_EIGHT
static const u32 QALIGN q_eight1[]={
#include "gemv4qweneight1.inc"
};
static const u32 QALIGN q_eight2[]={
#include "gemv4qweneight2.inc"
};
#endif
#ifdef QWEN_TWIN
static const u32 QALIGN q_twin1[]={
#include "gemv4qwentwin1.inc"
};
static const u32 QALIGN q_twin2[]={
#include "gemv4qwentwin2.inc"
};
#endif
#ifdef QWEN_THREE
static const u32 QALIGN q_three1[]={
#include "gemv4qwenthree1.inc"
};
static const u32 QALIGN q_three2[]={
#include "gemv4qwenthree2.inc"
};
static const u32 QALIGN q_threepair[]={
#include "gemv4qwenthreepair.inc"
};
static const u32 QALIGN q_threequad[]={
#include "gemv4qwenthreequad.inc"
};
#endif
#ifdef QWEN_SPILL
#if !defined(QWEN_EDGE2) || defined(QWEN_PING) || !defined(QWEN_ROW_STAGE)
#error incompatible spill layout
#endif
static const u32 QALIGN q_spill2[]={
#ifdef QWEN_SPILL8
#include "gemv4qwenspillwide2.inc"
#else
#include "gemv4qwenspill2.inc"
#endif
};
static u32 q_spill_vpm;
u32 hal_q_spill_vpm(void) { return q_spill_vpm; }
#endif
#ifdef QWEN_CROSS
static const u32 QALIGN q_cross1[]={
#ifdef QWEN_FRINGE
#include "gemv4qwenedge1.inc"
#else
#include "gemv4qwencross1.inc"
#endif
};
static const u32 QALIGN q_cross2[]={
#ifdef QWEN_EDGE2
#include "gemv4qwenedge2.inc"
#else
#include "gemv4qwencross2.inc"
#endif
};
#ifdef QWEN_EDGE_HINT
static const u32 QALIGN q_hint2[]={
#if QWEN_EDGE_HINT == 32
#include "gemv4qwenhint32.inc"
#elif QWEN_EDGE_HINT == 64
#include "gemv4qwenhint64.inc"
#else
#error Incorrect size for a down input line
#endif
};
#endif
#endif
#ifdef QWEN_SIX
static const u32 QALIGN q_six1[]={
#include "gemv4qwensix1.inc"
};
static const u32 QALIGN q_six2[]={
#ifdef QWEN_FOLD_QKV
#include "gemv4qwenfoldsix.inc"
#elif defined(QWEN_LOOP)
#include "gemv4qwensixloop.inc"
#else
#include "gemv4qwensix2.inc"
#endif
};
static const u32 QALIGN q_sixpair[]={
#include "gemv4qwensixpair.inc"
};
static const u32 QALIGN q_sixquad[]={
#include "gemv4qwensixquad.inc"
};
#endif
#ifdef QWEN_RESCUE
static const u32 QALIGN q_gather[]={
#include "gemv4qwengather.inc"
};
#ifdef QWEN_MAP
static const u32 QALIGN q_map1[]={
#include "qwenproject1.inc"
};
static const u32 QALIGN q_map2[]={
#include "qwenproject2.inc"
};
#endif
static u32 QALIGN q_addresses[2][192];
#endif
#ifdef QWEN_RANK
static const u32 QALIGN q_rank1[]={
#include "gemv4qwenrank1.inc"
};
static const u32 QALIGN q_rank2[]={
#include "gemv4qwenrank2.inc"
};
#ifdef QWEN_LEX
#include "qlex.h"
#endif
#endif
#ifdef QWEN_SPLIT
static const u32 QALIGN q_split1[]={
#ifdef QWEN_SHORT
#include "gemv4qwenshort1.inc"
#else
#include "gemv4qwensplit1.inc"
#endif
};
static const u32 QALIGN q_split2[]={
#ifdef QWEN_SHORT
#include "gemv4qwenshort2.inc"
#else
#include "gemv4qwensplit2.inc"
#endif
};
#endif
#ifdef QWEN_FIVE
static const u32 QALIGN q_five1[]={
#include "gemv4qwenfive1.inc"
};
static const u32 QALIGN q_five2[]={
#include "gemv4qwenfive2.inc"
};
#endif
#ifdef QWEN_AHEAD8
static const u32 QALIGN q_ahead8[]={
#include "gemv4qwenahead8.inc"
};
#endif
static const u32 QALIGN q_plane1[]={
#if defined(QWEN_DUO) && QWEN_DUO == 0
#include "gemv4qwenduo01.inc"
#elif defined(QWEN_DUO) && QWEN_DUO == 1
#include "gemv4qwenduo11.inc"
#elif defined(QWEN_DUO) && QWEN_DUO == 2
#include "gemv4qwenduo21.inc"
#elif QWEN_CHANNEL & 1
#include "gemv4qwenchannel1.inc"
#elif QWEN_ISSUE == 1
#include "gemv4qwenissue1.inc"
#elif defined(QWEN_FLOW)
#include "gemv4qwenflow1.inc"
#elif defined(QWEN_MERGE)
#include "gemv4qwenfast1.inc"
#elif defined(QWEN_FOUR)
#include "gemv4qwenfour1.inc"
#elif defined(QWEN_STREAM)
#include "gemv4qwenstream1.inc"
#else
#include "gemv4qwenplane1.inc"
#endif
};
static const u32 QALIGN q_plane2[]={
#if defined(QWEN_DUO) && QWEN_DUO == 0
#include "gemv4qwenduo02.inc"
#elif defined(QWEN_DUO) && QWEN_DUO == 1
#include "gemv4qwenduo12.inc"
#elif defined(QWEN_DUO) && QWEN_DUO == 2
#include "gemv4qwenduo22.inc"
#elif defined(QWEN_ZIP)
#include "gemv4qwenzip2.inc"
#elif QWEN_CHANNEL & 2
#include "gemv4qwenchannel2.inc"
#elif QWEN_ISSUE == 5
#include "gemv4qwenscatter2.inc"
#elif QWEN_ISSUE == 4
#include "gemv4qwencarry2.inc"
#elif QWEN_ISSUE == 3
#include "gemv4qwenspread2.inc"
#elif defined(QWEN_ISSUE)
#include "gemv4qwenissue2.inc"
#elif defined(QWEN_FLOW)
#include "gemv4qwenflow2.inc"
#elif defined(QWEN_MERGE)
#include "gemv4qwenfast2.inc"
#elif defined(QWEN_FOUR)
#include "gemv4qwenfour2.inc"
#elif defined(QWEN_STREAM)
#include "gemv4qwenstream2.inc"
#else
#include "gemv4qwenplane2.inc"
#endif
};
static const u32 QALIGN q_planepair[]={
#include "gemv4qwenplanepair.inc"
};
static const u32 QALIGN q_planequad[]={
#include "gemv4qwenplanequad.inc"
};
#ifdef QWEN_ROW
static const u32 QALIGN q_row1[]={
#ifdef QWEN_ROW192
#if defined(QWEN_FETCH_linear)
#include "gemv4qwenlinear1.inc"
#elif defined(QWEN_FETCH_oct) || defined(QWEN_FETCH_roll)
#include "gemv4qwenroll1.inc"
#elif defined(QWEN_FETCH_tile)
#include "gemv4qwentile1.inc"
#elif defined(QWEN_FETCH_ahead)
#include "gemv4qwenahead1.inc"
#elif defined(QWEN_FETCH_byte)
#include "gemv4qwenbyte1.inc"
#elif defined(QWEN_FETCH_hoist)
#include "gemv4qwenhoist1.inc"
#elif defined(QWEN_FETCH_even)
#include "gemv4qweneven1.inc"
#elif defined(QWEN_FETCH_ring6)
#include "gemv4qwenring61.inc"
#elif defined(QWEN_FETCH_ring8) || defined(QWEN_FETCH_mixed)
#include "gemv4qwenring81.inc"
#else
#include "gemv4qwencont1.inc"
#endif
#elif defined(QWEN_LATCH_fuse)
#include "gemv4qwenfuse1.inc"
#elif defined(QWEN_LATCH_fold) || defined(QWEN_LATCH_octave) || defined(QWEN_LATCH_warm)
#include "gemv4qwenfold1.inc"
#elif defined(QWEN_LATCH_penta)
#include "gemv4qwenpenta1.inc"
#elif defined(QWEN_LATCH_braid)
#include "gemv4qwenbraid1.inc"
#elif defined(QWEN_RUN)
#include "gemv4qwenrun1.inc"
#elif defined(QWEN_LINE)
#include "gemv4qwenline1.inc"
#else
#include "gemv4qwenrow1.inc"
#endif
};
static const u32 QALIGN q_row2[]={
#ifdef QWEN_ROW192
#if defined(QWEN_FETCH_linear)
#include "gemv4qwenlinear2.inc"
#elif defined(QWEN_FETCH_oct) || defined(QWEN_FETCH_roll)
#include "gemv4qwenroll2.inc"
#elif defined(QWEN_FETCH_tile)
#include "gemv4qwentile2.inc"
#elif defined(QWEN_FETCH_ahead) || defined(QWEN_FETCH_byte)
#include "gemv4qwenbyte2.inc"
#elif defined(QWEN_FETCH_hoist)
#include "gemv4qwenhoist2.inc"
#elif defined(QWEN_FETCH_even)
#include "gemv4qweneven2.inc"
#elif defined(QWEN_FETCH_ring6) || defined(QWEN_FETCH_mixed)
#include "gemv4qwenring62.inc"
#elif defined(QWEN_FETCH_ring8)
#include "gemv4qwenring82.inc"
#else
#include "gemv4qwencont2.inc"
#endif
#elif defined(QWEN_LATCH_fuse)
#include "gemv4qwenfuse2.inc"
#elif defined(QWEN_LATCH_warm) || defined(QWEN_WARM_DOWN)
#include "gemv4qwenwarm2.inc"
#elif defined(QWEN_LATCH_fold) || defined(QWEN_LATCH_octave)
#include "gemv4qwenfold2.inc"
#elif defined(QWEN_LATCH_penta)
#include "gemv4qwenpenta2.inc"
#elif defined(QWEN_LATCH_braid)
#include "gemv4qwenbraid2.inc"
#elif defined(QWEN_RUN)
#include "gemv4qwenrun2.inc"
#elif defined(QWEN_LINE)
#include "gemv4qwenline2.inc"
#else
#include "gemv4qwenrow2.inc"
#endif
};
#ifdef QWEN_ROW_WIDE
#ifdef QWEN_CLUSTER
#if QWEN_CLUSTER < 1 || (12 % QWEN_CLUSTER) || QWEN_ROW!=2 || !defined(QWEN_ROW_STAGE)
#error Cluster size must divide twelve in the staged wide QW41 layout
#endif
enum { QClusterStep=QWEN_CLUSTER*64, QClusterPanel=1536*896*5/8,
       QClusterRun=8*5*(896/32)*QClusterStep };
static inline u32 q_cluster_offset(u32 worker) {
  return (worker/QWEN_CLUSTER)*QClusterRun+(worker%QWEN_CLUSTER)*64;
}
#endif
static const u32 QALIGN q_span1[]={
#ifdef QWEN_CLUSTER
#include "gemv4qwencluster1.inc"
#elif QWEN_PREPARED_DUAL == 1
#include "gemv4qwendual1.inc"
#elif QWEN_PREPARED_DUAL == 4
#include "gemv4qwendual4.inc"
#elif defined(QWEN_CONDENSE)
#include "gemv4qwencondense.inc"
#elif QWEN_DUPLEX == 1
#include "gemv4qwenalternate.inc"
#elif QWEN_DUPLEX == 4
#include "gemv4qwenhalves.inc"
#else
#include "gemv4qwenspan1.inc"
#endif
};
static const u32 QALIGN q_span2[]={
#ifdef QWEN_CLUSTER
#include "gemv4qwencluster2.inc"
#elif QWEN_DUPLEX_PAIR == 1
#include "gemv4qwenalternate2.inc"
#elif QWEN_DUPLEX_PAIR == 4
#include "gemv4qwenhalves2.inc"
#elif QWEN_WARM_SPAN == 16
#include "gemv4qwenspanwarm.inc"
#elif QWEN_WARM_SPAN == 1
#include "gemv4qwenlinewarm.inc"
#else
#include "gemv4qwenspan2.inc"
#endif
};
static const u32 QALIGN q_spanpair[]={
#ifdef QWEN_CLUSTER
#include "gemv4qwenclusterpair.inc"
#else
#include "gemv4qwenspanpair.inc"
#endif
};
static const u32 QALIGN q_spanquad[]={
#ifdef QWEN_CLUSTER
#include "gemv4qwenclusterquad.inc"
#else
#include "gemv4qwenspanquad.inc"
#endif
};
#elif defined(QWEN_LATCH_octave)
static const u32 QALIGN q_octave2[]={
#include "gemv4qwenoctave2.inc"
};
#endif
#ifdef QWEN_ROW192
#ifdef QWEN_FETCH_oct
static const u32 QALIGN q_oct1[]={
#include "gemv4qwenoct1.inc"
};
static const u32 QALIGN q_oct2[]={
#include "gemv4qwenoct2.inc"
};
#endif
static const u32 QALIGN q_contpair[]={
#ifdef QWEN_FETCH_linear
#include "gemv4qwenlinearpair.inc"
#else
#include "gemv4qwencontpair.inc"
#endif
};
static const u32 QALIGN q_contquad[]={
#ifdef QWEN_FETCH_linear
#include "gemv4qwenlinearquad.inc"
#else
#include "gemv4qwencontquad.inc"
#endif
};
#endif
#endif
static u32 q_previous_input_type;
#endif
#ifdef QWEN_SCAN
static const u32 QALIGN q_code4_scan[] = {
#ifdef QWEN_BANK
#include "gemv4qwenbank.inc"
#else
#include "gemv4qwenscan.inc"
#endif
};
static u32 scan_width;
void hal_q_scan(u32 width) { scan_width=width; }
#endif
#ifdef QWEN_ONLINE
#ifdef QWEN_PARTIAL
static const u32 QALIGN q_code_partial[] = {
#include "qwenattnpart.inc"
};
#endif
static const u32 QALIGN q_code_attention[] = {
#if defined(QWEN_KV_BURST)
#include "qwenattnkvburst.inc"
#elif defined(QWEN_KV_PAIR)
#include "qwenattnkvpair.inc"
#elif defined(QWEN_COVER)
#if defined(QWEN_ROTATE) && defined(QWEN_STABLE_DUO)
#include "qwenattnflowkv.inc"
#elif defined(QWEN_STABLE_TRIO)
#include "qwenattncover3.inc"
#else
#include "qwenattncover.inc"
#endif
#elif defined(QWEN_ROTATE) && defined(QWEN_STABLE_DUO)
#include "qwenattnsteady.inc"
#elif defined(QWEN_ROTATE)
#include "qwenattnrotate.inc"
#elif defined(QWEN_STABLE_DUO)
#include "qwenattnstable.inc"
#elif defined(QWEN_STABLE_TRIO)
#include "qwenattnstable3.inc"
#elif defined(QWEN_TRIO)
#include "qwenattntrio.inc"
#elif defined(QWEN_SHARE_KV)
#include "qwenattnduo.inc"
#elif defined(QWEN_LAG) && QWEN_LAG == 0
#include "qwenattnlag0.inc"
#elif defined(QWEN_LAG) && QWEN_LAG == 8
#include "qwenattnlag8.inc"
#elif defined(QWEN_PIPE)
#include "qwenattnpipe.inc"
#else
#include "qwenattn.inc"
#endif
};
#endif
static const u32 QALIGN q_code4[] = {
#if defined(QWEN_HALF)
#include "gemv4qwenhalf.inc"
#elif defined(QWEN_CENTER) && defined(QWEN_HI)
#error Select a single QW41 decode kernel
#elif defined(QWEN_CENTER)
#include "gemv4qwensum.inc"
#elif defined(QWEN_HI)
#include "gemv4qwenhi.inc"
#elif defined(QWEN_FAST)
#include "gemv4qwen.inc"
#elif defined(SARA_FOLD_TMU)
#include "gemv4fold.inc"
#elif defined(SARA_FILL_BRANCH)
#include "gemv4slot.inc"
#elif defined(SARA_TMU_AHEAD)
#include "gemv4look.inc"
#elif defined(SARA_DUAL_Q4)
#include "gemv4dual.inc"
#else
#include "gemv4.inc"
#endif
};
#ifdef SARA_QUAD_Q4
static const u32 QALIGN q_code4_quad[] = {
#ifdef QWEN_HALF
#include "gemv4qwenhalfquad.inc"
#elif defined(QWEN_BURST)
#include "gemv4qwenburstquad.inc"
#elif defined(QWEN_FAST)
#include "gemv4qwenquad.inc"
#else
#include "gemv4quad.inc"
#endif
};
#endif
#ifdef SARA_PAIR_Q4
#ifdef QWEN_TWO
static const u32 QALIGN q_code4_two[] = {
#include "gemv4qwentwo.inc"
};
#endif
static const u32 QALIGN q_code4_pair[] = {
#ifdef QWEN_HALF
#include "gemv4qwenhalfpair.inc"
#elif defined(QWEN_BURST)
#include "gemv4qwenburstpair.inc"
#elif defined(QWEN_FAST)
#include "gemv4qwenpair.inc"
#elif defined(SARA_TMU_AHEAD)
#include "gemv4lookpair.inc"
#else
#include "gemv4pair.inc"
#endif
};
#endif
static u32 QALIGN q_uniforms[QMaxWorkers][32];
#else
static u32 QALIGN q_uniforms[QWorkers][16];
#endif
static volatile u32 QALIGN q_mail[16];
// The submitted ranges are initialized explicitly. Keep these half-MiB
// scratch buffers out of the uncached pre-USB startup clear.
#if defined(SARA_RECORD) || defined(SARA_DEV)
#define QSCRATCH __attribute__((section(".sara_work")))
#else
#define QSCRATCH
#endif
static float QALIGN QSCRATCH q_result[QBatch * QRows];
#ifdef QWEN_PING
enum { QBankSize = QBatch * QRows / 2 };
static u32 q_bank;
#endif
static float QALIGN QSCRATCH q_input[QBatch * QCols + 16];
#ifdef QWEN_BORROW_ONE
#if !defined(QWEN_ROW_WIDE) || !defined(QWEN_ROW_STAGE) || QWEN_ROW!=2 || QWEN_SETUP!=3
#error Single-position borrow needs the raw width-one QW41 path
#endif
// One raw position has exactly the uniform stream's layout. Borrow only
// statically backed, identity-mapped inputs until the matching wait. All
// output writes still target q_result. Stack and model addresses use the
// ordinary copy. Exclude the shared driver buffers, including the banks.
static inline int q_static_input(const float *x,u32 k) {
  extern byte __bss_end[],__runtime_end[];
  const u32 at=(u32)x, end=(u32)__runtime_end;
  if(!k || k>QCols || (at&3) || at<(u32)__bss_end ||
     at>=end || k*4>end-at) return 0;
  return (at+4*k<=(u32)q_result || at>=(u32)q_result+sizeof(q_result)) &&
         (at+4*k<=(u32)q_input  || at>=(u32)q_input+sizeof(q_input));
}
static inline int q_borrow_single(const float *x,u32 n,u32 k) {
  return n==1 && q_static_input(x,k);
}
#endif
static u32 q_error, q_initialized, q_pending, q_started, q_status;
#ifdef QWEN_ROW
// A given source can be shared only within a Rust-borrowed group.
// Keep its address for identity, never dereference it after preparation.
static u32 q_row_source;
#ifdef QWEN_ROW_STAGE
// A staged kernel may use the raw stream at one decode width and
// corrected values at another. A reuse hint alone cannot identify a
// raw prefill, a raw tail or the two source positions of a pair.
static u32 q_raw_n, q_raw_k, q_raw_stride;
static void q_raw_tag(const float *x,u32 n,u32 k,u32 stride) {
  q_row_source=(u32)x;
  q_raw_n=n;
  q_raw_k=k;
  q_raw_stride=stride;
}
#ifdef QWEN_FEED
#include "qfeed.h"
#endif
#endif
#ifdef QWEN_ROW_STAGE
// While the GPU consumes the raw tail, the ARM fills a completely
// disjoint slice. Even the two ends occupy different cache lines.
enum { QRowOffset=2*QCols };
_Static_assert(QRowOffset%16==0,"row buffer alignment");
#else
enum { QRowOffset=0 };
#endif
_Static_assert(QRowOffset+2*(QCols+QCols/32)<=QBatch*QCols, "row input");
static u32 q_row_type(u32 n,u32 k){ return 8+n+((k==4864)?2:0); }
#if defined(QWEN_CASCADE) && defined(QWEN_FEED)
// The final up job reads only the staged row above QRowOffset. Products
// below it are private until BOTH halves have been validated and written.
_Static_assert(QRowOffset>=2*4864, "nonoverlapping cascade input");
static u32 q_cascade_source;
#ifdef QWEN_PANEL
u32 hal_q_cascade_panel(float *gate,const float *up,u32 last) {
#else
u32 hal_q_cascade_stage(const float *gate,u32 last) {
#endif
  const u32 previous=q_cascade_source;
  q_cascade_source=0;
  if (!gate || last>1 || q_error || q_bank!=2 ||
      q_previous_input_type!=q_row_type(2,896) ||
      (last && (q_pending || previous!=(u32)gate)) || (!last && previous))
    return 12;
  const u32 i=last ? 3072 : 0;
#ifdef QWEN_PANEL
  // At the first call V3D can still be writing the second bank. Do
  // not touch its results, or the live staged row above QRowOffset.
  if(up!=q_result+last*QBankSize || ((u32)gate & 3))return 12;
  const u32 n=last ? 1536 : 3072;
#if QWEN_PANEL == 8
  extern u32 qw_feed_span(float *,const float *,float *,u32);
  if(qw_feed_span(gate+i,up,q_input+2*i,n))return 14;
#elif QWEN_PANEL == 256
  extern u32 qw_mul_checked(const float *,float *,u32);
  for(u32 j=0;j<n;j+=256) {
    float *g=gate+i+j;
    if(qw_mul_checked(up+j,g,256) || qw_mul_checked(up+n+j,g+4864,256))return 14;
    qw_interleave2(q_input+2*(i+j),g,g+4864,256);
  }
#else
#error Unsupported cascade staging span
#endif
  // Tail products were completed during the first gate job.
  if(last) qw_interleave2(q_input+2*4608,gate+4608,gate+4864+4608,256);
#else
  qw_interleave2(q_input+2*i,gate+i,gate+4864+i,last ? 4864-3072 : 3072);
#endif
  if (last) {
    q_raw_tag(gate,2,4864,4864);
    q_previous_input_type=0;
  } else {
    q_cascade_source=(u32)gate;
  }
  return 0;
}
#endif
static void q_row_prepare(const float *x,u32 k,u32 n) {
  extern void qw_pack_row(float *, const float *, u32, u32);
  qw_pack_row(q_input+QRowOffset,x,k,n);
  q_row_source=(u32)x;
  q_previous_input_type=q_row_type(n,k);
}
#if defined(QWEN_ROW_STAGE) && !defined(QWEN_ROW_UP)
// Called exclusively in the down-tail callback. A missed window is safe:
// q_submit prepares the next row synchronously if the tags do not match.
void hal_q_stage_down(const float *x,u32 n) {
  if(q_pending && !q_error && x && n && n<=2 && (QWEN_ROW & n))
    q_row_prepare(x,4864,n);
}
#ifdef QWEN_FOLD_O
// The 128 raw rows keep using their own interleaved prefix of q_input.
void hal_q_stage_o(const float *x) {
  if(q_pending && !q_error && x) q_row_prepare(x,896,2);
}
#endif
#endif
#endif
static u32 q_previous, q_min_us, q_max_us, q_fault;
#if defined(SARA_STRIDE_PROBE) && defined(QWEN)
static u32 q_poll_calls;
#endif

// The ARM1176 and VC4 can observe different lines if the QPU bypasses
// the shared cache (0xc alias). Keep the existing alias on all shared
// buffers, including input/output reused across back-to-back jobs.
static inline u32 q_shared(const volatile void *p) {
  return (u32)p | 0x40000000u;
}
#ifdef QWEN_READ
// Only immutable model bytes are eligible. Keep a shared alias for
// every temporary, transfer buffer, output, uniform and generated row.
static inline int q_model_range(const byte *codes,u32 len) {
  extern unsigned char __model_start[];
  const u32 at=(u32)codes;
  return len && at>=(u32)__model_start && len<=309012032 &&
         at-(u32)__model_start<=309012032-len;
}
#if defined(QWEN_SUFFIX_READ) && (QWEN_SUFFIX_READ & 1)
static inline u32 q_pair_alias(const byte *g,const byte *u,u32 n) {
  const u32 len=256*896*5/8;
  return ((n<=2 && q_model_range(g,len) && q_model_range(u,len)) ? QWEN_READ : 1u)<<30;
}
#endif
#endif
#ifdef QWEN_CLEAN_ONLY
// ARM1176 TRM table 3-71. RA must allow whole-cache maintenance.
// This is an observation of the current privileged state, never a change
// to the controller. Bit 0 records a clean and bit 1 records a fallback.
static u32 q_publish_seen;
u32 hal_q_publish_modes(void) { return q_publish_seen; }
static inline int q_clean_allowed(u32 aux, u32 psr) {
  return !(aux & BIT(4)) && (psr & 0xc0u) == 0xc0u;
}
#endif
static inline void q_publish(void) {
  // Single ARM core, no interrupts. The current DMA job has finished. A
  // full D clean/invalidate is bounded by cache size, not by tile size.
#ifdef QWEN_CLEAN_ONLY
  u32 aux, psr;
  __asm__ volatile("mrc p15,0,%0,c1,c0,1" : "=r"(aux));
  __asm__ volatile("mrs %0,cpsr" : "=r"(psr));
  if (q_clean_allowed(aux, psr)) {
    // Publish all writes, including poisoned output lines. The only DMA
    // destination is q_result, with exclusive ownership until the wait.
    // hal_q_output still discards those lines before any CPU read.
    q_publish_seen |= 1;
    __asm__ volatile("mcr p15,0,%0,c7,c10,0" ::"r"(0) : "memory");
    drain();
    return;
  }
  q_publish_seen |= 2;
#endif
  __asm__ volatile("mcr p15,0,%0,c7,c14,0" ::"r"(0) : "memory");
  drain();
}

#ifdef QWEN_BUS
// A read-only snapshot after the ARM traffic burst. The normal wait
// still owns completion, timeouts and the final cache barrier.
u32 hal_q_bus_busy(void) {
  if(!q_initialized || q_error || q_pending!=12)return 0;
  return ((QV3D(0x43c)>>16)&255)<12;
}
#endif
static void q_poll(void) {
  if (!q_pending) return;
#if defined(SARA_STRIDE_PROBE) && defined(QWEN)
  ++q_poll_calls;
#endif
  u32 before = NOW - q_started;
  q_status = QV3D(0x43c);
  if (((q_status >> 16) & 255) == q_pending) {
    q_max_us = NOW - q_started;
    q_min_us = q_previous;
    q_pending = 0;
    drain();
  } else if (before > QLimitUs) {
    q_fault = QV3D(0xf20);
    q_pending = 0;
    q_error = 10;
  } else {
    q_previous = before;
  }
}

#ifdef SARA_STRIDE_PROBE
static u32 q_count_request;
static void q_count_start(void);
#endif
#ifdef QWEN_FILL_ARM
#include "qfill.h"
#else
#ifdef QWEN_FAST
// All submissions have positive lengths in whole 16-lane vectors.
static inline void q_poison(float *dst,u32 count) {
  // Poison every output before publishing it. 0xffffffff is a quiet NaN.
  static const u32 QALIGN nan_bits[16]={[0 ... 15]=0xffffffffu};
  __asm__ volatile(
      "vldmia %2,{s0-s15}\n"
      "1: vstmia %0!,{s0-s15}\n"
      "subs %1,%1,#16\n"
      "bne 1b" : "+&r"(dst),"+&r"(count)
      : "r"(nan_bits) : "cc","memory","d0","d1","d2","d3","d4","d5","d6","d7");
}
#endif
static inline void q_fill_result(float *dst,u32 count) {
  for (u32 i=0;i<count;i++) dst[i]=__builtin_nanf("");
}
#endif
#ifdef QWEN_SPILL
static inline const u32 *q_spill_entry(const u32 *code,u32 idx) {
  // q_cross2 is also used by all twelve workers on the gate/up job.
  return code==q_spill2 && idx<8 ? q_cross2 : code;
}
#endif
#ifdef QWEN_CHAIN_DOWN
static const u32 QALIGN q_chain_down[] = {
#include "gemv4qwenchaindown.inc"
};
// The first eight workers also process 128 raw rows. The other four
// start at the unmodified fold2 suffix of the very same code allocation.
static inline const u32 *q_down_entry(const u32 *code, u32 idx) {
  _Static_assert(sizeof(q_chain_down)>sizeof(q_row2),"chain prefix");
  return code==q_chain_down && idx>=8 ?
      q_chain_down+(sizeof(q_chain_down)-sizeof(q_row2))/sizeof(u32) : code;
}
#endif
#ifdef QWEN_STRIPE
#include "qorder.h"
#endif
#ifdef QWEN_SOLO
static const u32 QALIGN q_first_down[] = {
#include "gemv4qwenfirstdown.inc"
};
static const u32 QALIGN q_last_down[] = {
#include "gemv4qwenlastdown.inc"
};
static inline const u32 *q_solo_entry(const u32 *code, u32 idx) {
  return code==q_first_down && idx<8 ? q_code4 : code;
}
#endif
#ifdef QWEN_PREFIX
static const u32 QALIGN q_start_down[] = {
#include "gemv4qwenstartdown.inc"
};
static const u32 QALIGN q_resume_down[] = {
#include "gemv4qwenresumedown.inc"
};
static inline const u32 *q_prefix_entry(const u32 *code, u32 idx) {
  return code==q_start_down && idx<8 ? q_cross2 : code;
}
#endif
static void q_start(const u32 *code, u32 workers) {
#if defined(QWEN_CASCADE) && defined(QWEN_FEED)
  q_cascade_source=0;
#endif
  QV3D(0xe00) = 0;
  QV3D(0xe2c) = 0;
  QV3D(0xe30) = ~0u;
  QV3D(0x020) = BIT(2);
#ifdef QWEN_KEEP_IC
  // SLCACTL, BCM2835 VC4 guide p.94. The startup probe clears ICCS
  // before running any job. This image never replaces its own QPU code.
  QV3D(0x024) = q_initialized ? 0x0f0f0f00 : 0x0f0f0f0f;
#else
  QV3D(0x024) = 0x0f0f0f0f;
#endif
  QV3D(0x43c) = BIT(0) | BIT(7) | BIT(8) | BIT(16);
  drain();
  q_previous = q_min_us = q_max_us = 0;
#ifdef SARA_STRIDE_PROBE
  if (q_count_request) q_count_start();
#endif
  q_pending = workers;
  q_started = NOW;
  for (u32 i=0; i<workers; i++) {
    u32 idx = i;
#ifdef QWEN_STRIPE
    idx = q_panel_index(code,workers,i);
#endif
#if defined(QWEN_FAST) && QW_ORDER == 1
    if (workers==8 || workers==12) {
      const u32 groups = workers / 4;
      idx = i / groups + 4*(i % groups);
    }
#endif
    // Compose the selectors. A non-matching pair selector must leave
    // the single-position tail selected for this worker intact.
    const u32 *entry=code;
#ifdef QWEN_SOLO
    entry=q_solo_entry(entry,idx);
#endif
#ifdef QWEN_PREFIX
    entry=q_prefix_entry(entry,idx);
#endif
#ifdef QWEN_CHAIN_DOWN
    entry=q_down_entry(entry,idx);
#endif
#ifdef QWEN_SPILL
    entry=q_spill_entry(entry,idx);
#endif
#ifdef QWEN_MIXED_FIVE
    // A complete down has 56 SIMD vectors: 8*5 + 4*4. Choose the
    // entry by uniform index, independent of which physical QPU runs it.
    if (idx>=8 && code==q_five1) entry=q_plane1;
    if (idx>=8 && code==q_five2) entry=q_plane2;
#endif
    QV3D(0x434) = q_shared(q_uniforms[idx]);
    QV3D(0x430) = q_shared(entry);
  }
  drain();
}

u32 hal_q_wait(void) {
  while (q_pending) {
#if defined(QWEN) && QW_BACKOFF > 0
    // Diagnostic: space out MMIO reads on the shared interconnect.
    // Continue to service the USB endpoints during long outstanding jobs.
    for (int i=0; i<8 && q_pending; i++) {
      q_poll();
      if (q_pending) {
        u32 ticks = QW_BACKOFF;
        __asm__ volatile("1: subs %0,%0,#1\n"
                         "bne 1b" : "+r"(ticks) : : "cc","memory");
      }
    }
#else
    for (int i=0; i<64 && q_pending; i++) q_poll();
#endif
    if (q_pending) usb_poll();
  }
  return q_error;
}
u32 hal_q_start_us(void) { return q_started; }
u32 hal_q_min_us(void) { return q_min_us; }
u32 hal_q_max_us(void) { return q_max_us; }
u32 hal_q_status(void) { return q_status; }
u32 hal_q_fault(void) { return q_fault; }
u32 hal_q_v3d(void) { return boost.first.v3d; }

#if defined(QWEN_CHAIN_DOWN) || defined(QWEN_CHAIN_GATE)
#include "qchain.h"
#endif

static int q_enable(void) {
  q_mail[0] = 28;
  q_mail[1] = 0;
  q_mail[2] = 0x30012;
  q_mail[3] = 4;
  q_mail[4] = 0;
  q_mail[5] = 1;
  q_mail[6] = 0;
  clean(q_mail, sizeof q_mail);
  drain();
  const u32 request = bus(q_mail) | 8;
  u32 start = NOW;
  while (REG(0x2000b8b8) & BIT(31)) {
    usb_poll();
    if (NOW - start > 100000) return 2;
  }
  REG(0x2000b8a0) = request;
  do {
    if (!(REG(0x2000b898) & BIT(30)) && REG(0x2000b880) == request) {
      discard(q_mail, sizeof q_mail);
      if (q_mail[1] != BIT(31) || q_mail[2] != 0x30012 ||
          q_mail[4] != (BIT(31)|4)) return 4;
      return q_mail[5] == 0 ? 0 : 5;
    }
    usb_poll();
  } while (NOW-start < 300000);
  return 6;
}

u32 hal_q_init(void) {
  if (q_error || q_initialized) return q_error;
#if (QWEN_SETUP & 1)
  // Check the exact ARM code once, using the two HAL scratch arrays.
  // A non-contiguous source for the smaller cases catches bad strides.
  for(u32 i=0;i<2*QCols;i++) q_result[i]=(float)(i+1);
  for(u32 k=32;k<=QCols;k+=32){
    q_input[2*k]=-1;
    q_prepare_input(q_input,q_result,2,k,QCols,1,0,0);
    for(u32 i=0;i<k;i++){
      if(q_input[2*i]!=q_result[i] || q_input[2*i+1]!=q_result[QCols+i])
        return q_error=22;
    }
    if(q_input[2*k]!=-1) return q_error=22;
    if(!(k%512)) usb_poll();
  }
#endif
  // Refuse unknown boards (in particular QEMU's unimplemented V3D).
  if (boost.error || boost.first.v3d == ~0u || !boost.first.v3d) return 1;
  q_error = q_enable();
  if (q_error) return q_error;
  if ((QV3D(0) & 0xffff) != 0x3356) return q_error = 11;
  clean(q_code, sizeof q_code);
#ifdef QWEN_FACTORS
  clean(q_factor1,sizeof q_factor1);
  clean(q_factor2,sizeof q_factor2);
#endif
#ifdef SARA_DIRECT
  clean(q_code4, sizeof q_code4);
#ifdef QWEN_PLANE
#ifdef QWEN_PACKED8
  clean(q_mixed8,sizeof q_mixed8);
#endif
#ifdef QWEN_DEPTH3
  clean(q_flow3,sizeof q_flow3);
  clean(q_burst3,sizeof q_burst3);
  clean(q_cross3,sizeof q_cross3);
#endif
#ifdef QWEN_END
  clean(q_end1,sizeof q_end1);
  clean(q_end2,sizeof q_end2);
#endif
#ifdef QWEN_TWIN
  clean(q_twin1,sizeof q_twin1);
  clean(q_twin2,sizeof q_twin2);
#endif
#ifdef QWEN_EIGHT
  clean(q_eight1,sizeof q_eight1);
  clean(q_eight2,sizeof q_eight2);
#endif
#ifdef QWEN_THREE
  clean(q_three1,sizeof q_three1);
  clean(q_three2,sizeof q_three2);
  clean(q_threepair,sizeof q_threepair);
  clean(q_threequad,sizeof q_threequad);
#endif
#ifdef QWEN_CROSS
  clean(q_cross1,sizeof q_cross1);
  clean(q_cross2,sizeof q_cross2);
#ifdef QWEN_EDGE_HINT
  clean(q_hint2,sizeof q_hint2);
#endif
#ifdef QWEN_SOLO
  clean(q_first_down,sizeof q_first_down);
  clean(q_last_down,sizeof q_last_down);
#endif
#ifdef QWEN_PREFIX
  clean(q_start_down,sizeof q_start_down);
  clean(q_resume_down,sizeof q_resume_down);
#endif
#ifdef QWEN_SPILL
  // VC4 table 69. Inspect the existing reservation, never change it.
  q_spill_vpm=QV3D(0x504) & 31u;
  clean(q_spill2,sizeof q_spill2);
#endif
#endif
#ifdef QWEN_SIX
  clean(q_six1,sizeof q_six1);
  clean(q_six2,sizeof q_six2);
  clean(q_sixpair,sizeof q_sixpair);
  clean(q_sixquad,sizeof q_sixquad);
#endif
#ifdef QWEN_RANK
#ifdef QWEN_RESCUE
  clean(q_gather,sizeof q_gather);
#ifdef QWEN_MAP
  clean(q_map1,sizeof q_map1);
  clean(q_map2,sizeof q_map2);
#endif
#endif
  clean(q_rank1,sizeof q_rank1);
  clean(q_rank2,sizeof q_rank2);
#ifdef QWEN_LEX
  clean(q_lex1,sizeof q_lex1);
  clean(q_lex2,sizeof q_lex2);
  clean(q_lexpair,sizeof q_lexpair);
  clean(q_lexquad,sizeof q_lexquad);
  clean(q_lexrank1,sizeof q_lexrank1);
  clean(q_lexrank2,sizeof q_lexrank2);
#endif
#endif
#ifdef QWEN_SPLIT
  clean(q_split1,sizeof q_split1);
  clean(q_split2,sizeof q_split2);
#endif
#ifdef QWEN_FIVE
  clean(q_five1,sizeof q_five1);
  clean(q_five2,sizeof q_five2);
#endif
#ifdef QWEN_ROW
  clean(q_row1,sizeof q_row1);
  clean(q_row2,sizeof q_row2);
#ifdef QWEN_ROW_WIDE
  clean(q_span1,sizeof q_span1);
  clean(q_span2,sizeof q_span2);
  clean(q_spanpair,sizeof q_spanpair);
  clean(q_spanquad,sizeof q_spanquad);
#elif defined(QWEN_LATCH_octave)
  clean(q_octave2,sizeof q_octave2);
#endif
#ifdef QWEN_ROW192
#ifdef QWEN_FETCH_oct
  clean(q_oct1,sizeof q_oct1);
  clean(q_oct2,sizeof q_oct2);
#endif
  clean(q_contpair,sizeof q_contpair);
  clean(q_contquad,sizeof q_contquad);
#endif
#endif
  clean(q_plane1,sizeof q_plane1);
#ifdef QWEN_AHEAD8
  clean(q_ahead8,sizeof q_ahead8);
#endif
  clean(q_plane2,sizeof q_plane2);
  clean(q_planepair,sizeof q_planepair);
  clean(q_planequad,sizeof q_planequad);
#endif
#ifdef QWEN_ONLINE
  clean(q_code_attention, sizeof q_code_attention);
#ifdef QWEN_PARTIAL
  clean(q_code_partial, sizeof q_code_partial);
#endif
#endif
#ifdef QWEN_SCAN
  clean(q_code4_scan, sizeof q_code4_scan);
#endif
#ifdef SARA_PAIR_Q4
  clean(q_code4_pair, sizeof q_code4_pair);
#ifdef QWEN_TWO
  clean(q_code4_two, sizeof q_code4_two);
#endif
#ifdef SARA_QUAD_Q4
  clean(q_code4_quad, sizeof q_code4_quad);
#endif
#endif
#endif
  drain();
  q_start(q_code + sizeof q_code / sizeof *q_code - 6, 1);
  if (hal_q_wait()) return q_error;
  q_initialized = 1;
  return 0;
}

// Submit one rectangular SFM2 frame. All dimensions are checked here as
// well as in Rust. Scales are rounded once by the same ARM VFP routine.
static inline u32 q_submit(const byte *codes, const float *scales, const float *x,
                           u32 m, u32 k, u32 group, u32 n, u32 input_stride,
                           u32 pitch, const byte *tail, u32 head_bytes,
                           const struct QJobs *jobs) {
#ifndef SARA_DIRECT
  (void)tail;
  (void)head_bytes;
#endif
#ifdef QWEN_DEPTH3
  const int third=q_verify_three && n==3;
#else
  const int third=0;
#endif
#ifdef QWEN_WIDE
  // The existing 16x4096 scratch is sufficient for a single larger
  // output. Retain the tight bounds on all multi-column/pre-fill jobs.
  const int wide = ((n<=2 && m<=15360) || (third && m<=4608)) &&
                   tail && jobs && k==896 && group==32;
#else
  const int wide = 0;
#endif
#ifdef SARA_PITCH
  // Only row starts of the code matrix move. The scale, input and
  // multiply counts continue to use the number of live coefficients.
  if (pitch < k || pitch > QPitch || pitch % 4 || (m > QRows && !wide) ||
      (pitch != k && (k != 4096 || m > 1280))) return 12;
#endif
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !m || m%128 || (m>QRows && !wide) ||
      !k || k%32 || k>QCols || !group || group%32 || group>QRows ||
      !n || n>QBatch || input_stride<k || input_stride>QStride ||
      (!wide && m*k>4096*1280) || ((u32)codes & 31) || ((u32)scales & 31)) return 12;
#ifdef SARA_DIRECT
  // Packed lengths are in bytes. A complete bundle is 16 rows of k/2.
  if (tail && (head_bytes > m*k/2 || head_bytes%(8*k) ||
               (((u32)codes | (u32)tail) & 63))) return 12;
#endif
  float *result=q_result;
#ifdef QWEN_PING
  // Two independent halves of the existing HAL scratch. A timed-out
  // transfer never references Rust-owned or temporary storage.
  q_bank=jobs?jobs->bank:0;
  if (q_bank) {
    if (!wide || q_bank>2 || m*n>QBankSize) return 12;
    result+=(q_bank-1)*QBankSize;
  }
#endif
  const u32 stride = (k+group-1)/group;
#ifdef SARA_PAIR_Q4
  const u32 paired = tail && n > 1;
#else
  const u32 paired = 0;
#endif
#ifdef SARA_QUAD_Q4
  _Static_assert(QBatch % 4 == 0, "quad scratch needs complete groups");
  const u32 quad = paired && !third && q_use_quad(n);
#else
  const u32 quad = 0;
#endif
#ifdef SARA_INPUT_REUSE
  // Only the direct path has jobs. The group ends before any operation
  // that may overwrite x or the input scratch. Always publish afterwards.
#ifdef QWEN_PLANE
  const int planes=jobs && jobs->panel;
  const u32 slots=planes?jobs->panel:4;
#ifdef QWEN_FACTORS
  const unsigned char *factors=0;
  if(q_factive && planes && n<=2 && slots==4 && m==768 && k==4864){
    for (u32 layer=0;layer<24;layer++)
      if(q_fcodes[layer]==codes){factors=q_fscale[layer];break;}
    if(!factors)return 12;
  }
#endif
  if(third && (slots!=4 || !paired || input_stride!=k || !jobs)) return 12;
#ifdef QWEN_EIGHT
  const int adjacent=planes && slots==4 && m==4608 && k==896 && n<=2 && n>=QWEN_EIGHT;
#endif
#if defined(QWEN_ROW192)
  if (slots!=4 && slots!=1
#ifdef QWEN_SIX
      && slots!=6
#endif
  ) return 12;
  // Four complete vectors share a DMA. No partial batches or K groups.
  if(slots==1 && (m%768 || !((k==896 && m<=4608) ||
                              (k==4864 && m==768))))return 12;
#ifdef QWEN_ROW_UP
  if(slots==1 && k!=896)return 12;
#endif
#elif defined(QWEN_ROW_WIDE)
  if (slots!=4 && slots!=8
#ifdef QWEN_SIX
      && slots!=6
#endif
  ) return 12;
  // Multi-input jobs are cut at complete 1536-row panel boundaries.
  if (slots==8 && (m>4608 || k!=896))return 12;
#elif defined(QWEN_THREE)
  if (slots!=4 && slots!=3) return 12;
#elif defined(QWEN_SIX)
  if (slots!=4 && slots!=6) return 12;
#else
  if (slots!=4) return 12;
#endif
  if(planes && (m%(slots*192) || jobs->count!=12 || !tail || group!=32 || input_stride!=k))return 12;
#ifdef QWEN_LEX
  const int lexical=q_lex_panel(codes,m,k);
  if(lexical && (!planes || slots!=4 || third))return 12;
#endif
#ifdef QWEN_ROW
#ifdef QWEN_ROW192
  const int row_job=planes && slots==1 && n<=2;
#else
  const int row_job=planes && n<=2 && ((QWEN_ROW & n)
#ifdef QWEN_CONDENSE
                    || (slots==8 && n==1)
#endif
                    ) &&
#ifdef QWEN_ROW_WIDE
                    (slots==8 || (slots==4 && m==768 && k==4864)
#ifdef QWEN_FOLD_O
                     || (slots==4 && n==2 && m==768 && k==896)
#endif
                    );
#else
                    slots==4 && ((m==4608 && k==896) || (m==768 && k==4864));
#endif
#endif
#ifdef QWEN_LATCH_penta
  const int row_dot=0; // FIFO-only control uses the existing raw input.
#elif defined(QWEN_FOLD_QKV)
  // Only change the uniform format of the six-slot pair. The program
  // is selected by the existing slots==6 path, never by q_row2.
  if (planes && slots==6 && n==2 && (m!=1152 || k!=896)) return 12;
  const int row_dot=row_job || (planes && slots==6 && n==2);
#else
  const int row_dot=row_job;
#endif
  // No interleaved scratch from the previous tail may be reused here,
  // nor may the next raw tail consume prepared values.  Gate -> up can.
  const u32 input_type=row_dot ? q_row_type(n,k) : 0;
#elif defined(QWEN_PACKED8)
  const int mixed=q_mix && planes && slots==4 && n==2 &&
#if defined(QWEN_PACK_UP) && defined(QWEN_PACK_DOWN)
#error "Choose one or both activation groups by a single qwen-pack-* feature"
#elif defined(QWEN_PACK_UP)
      m==4608 && k==896;
#elif defined(QWEN_PACK_DOWN)
      m==768 && k==4864;
#else
      ((m==4608 && k==896)||(m==768 && k==4864));
#endif
  const u32 input_type=mixed?7:0;
#elif defined(QWEN_END)
  // A raw panel and a 32+1 tail never share their uniform stream.
  const int packed_end=jobs && !planes && m==128 && k==4864 && n<=2 && n>=QWEN_END;
  const u32 input_type=packed_end ? 2+n : 0;
#elif defined(QWEN_STREAM)
  const u32 input_type=0;
#else
  const u32 input_type=planes && n<=2 ? n:0;
#endif
  const int reuse_input=jobs && jobs->reuse_input && q_previous_input_type==input_type
#ifdef QWEN_ROW_STAGE
                         && q_row_source==(u32)x
                         && (row_dot || (q_raw_n==n && q_raw_k==k && q_raw_stride==input_stride))
#elif defined(QWEN_ROW)
                         && (!row_dot || q_row_source==(u32)x)
#endif
                         ;
  q_previous_input_type=input_type;
#ifdef QWEN_ROW_STAGE
  if(!row_dot) q_raw_tag(x,n,k,input_stride);
#endif
#else
  const int reuse_input = jobs && jobs->reuse_input;
#endif
#else
  const int reuse_input = 0;
#endif
#ifdef QWEN_DIRECT_O
  // Only the immediately preceding paired Attention result has the
  // [left,right] layout. The producer marks each O tile independently.
  const int direct_o=jobs && jobs->direct_o;
  if (direct_o) {
    if (jobs->direct_o!=1 || jobs->reuse_input || n!=2 || !paired || quad ||
        k!=896 || input_stride!=k || group!=32 || input_type || row_dot ||
        !((m==768 && planes && slots==4) || (m==128 && !planes)) ||
        head_bytes!=m*k/2 || !q_static_input(x,1792)) return 12;
    // This job never filled the ordinary staging area. Even the same
    // address passed to a later, non-interleaved job must be copied.
    q_raw_n=0;
    q_row_source=0;
    q_previous_input_type=~0u;
  } else
#endif
#ifdef QWEN_FAST
#ifdef QWEN_PLANE
#ifdef QWEN_PACKED8
  if(mixed){
    if(!reuse_input){
      extern u32 qw_pack8(float *dst,const float *src,u32 k);
      u32 t=NOW;
      if(qw_pack8(q_input,x,k))return 14;
      q_mix_us+=(u32)(NOW-t);
      ++q_mix_n;
    }
  } else
#endif
  if (input_type) {
    if (input_stride!=k || !tail || group!=32) return 12;
    if(!reuse_input){
#ifdef QWEN_ROW
      q_row_prepare(x,k,n);
#else
#ifdef QWEN_END
      extern void qw_pack_center(float*,const float*,u32);
#else
      extern void qw_pack_bank(float*,const float*,u32);
#endif
      extern void qw_pack_two(float*,const float*,u32);
#ifdef QWEN_END
      if(n==1) qw_pack_center(q_input,x,k);
#else
      if(n==1) qw_pack_bank(q_input,x,k);
#endif
      else qw_pack_two(q_input,x,k);
#endif
    }
  } else
#endif
#ifdef QWEN_TWO
  if (n==2) {
    if (!paired || quad || input_stride!=k) return 12;
    if (!reuse_input) {
      extern void qw_pack_two(float *dst, const float *src, u32 k);
      qw_pack_two(q_input,x,k);
    }
  } else
#endif
  if (n==1) {
    if (!reuse_input
#ifdef QWEN_BORROW_ONE
        && !q_borrow_single(x,n,k)
#endif
       ) {
#ifdef QWEN_CENTER
      _Static_assert(QBatch * QCols >= QCols + QCols / 32, "group corrections");
      extern void qw_pack_center(float *dst, const float *src, u32 k);
      qw_pack_center(q_input, x, k);
#else
#ifdef QWEN_BANK
      if (scan_width) {
        extern void qw_pack_bank(float*,const float*,u32);
        qw_pack_bank(q_input,x,k);
      } else
#endif
      {
      const float *src=x;
      float *dst=q_input;
      u32 count=k;
      // Every projection has a positive width divisible by 32.
      __asm__ volatile(
          "1: pld [%0,#128]\n"
          "vldmia %0!,{s0-s15}\n"
          "subs %2,%2,#16\n"
          "vstmia %1!,{s0-s15}\n"
          "bne 1b" : "+&r"(src),"+&r"(dst),"+&r"(count)
          : : "cc","memory","d0","d1","d2","d3","d4","d5","d6","d7");
      }
#endif
    }
  } else
#endif
  q_prepare_input(q_input, x, n, k, input_stride, paired, quad, reuse_input);
  const float *raw=q_input;
#ifdef QWEN_DIRECT_O
  if (direct_o) raw=x;
#endif
#ifdef QWEN_BORROW_ONE
  if(q_borrow_single(x,n,k)) raw=x;
#endif
  const u32 workers = jobs ? jobs->count : QWorkers;
  if (workers < QWorkers || workers > QMaxWorkers || (!tail && jobs)) return 12;
#ifdef QWEN_RAW_HEAD
  const int raw_head=!planes && tail && jobs && workers==12 && n==2 && k==896 &&
      (m==2176 || (m>=6656 && m<=10752)) && group==32 &&
      input_stride==k && head_bytes==m*k/2;
#endif
#if defined(QWEN_SUFFIX_READ) && (QWEN_SUFFIX_READ & 2)
  const u32 tail_alias = (!planes && tail && jobs && workers==8 && n<=2 &&
        m==128 && k==4864 && group==32 && head_bytes==m*k/2 &&
        q_model_range(codes,m*(k*5/8)) ? QWEN_READ : 1u)<<30;
#endif
  u32 row = 0;
#if defined(QWEN_PLANE) && (QWEN_SETUP & 2)
  if(planes && (n<=2 || third)) {
    // The panel program consumes six uniforms. No stride, split or
    // prefill descriptors. Check every bundle before publishing them.
    if(k<64 || head_bytes!=m*k/2) return 12;
    const u32 blocks=slots==6?m/1152:slots==3?m/576:m/768;
#ifdef QWEN_READ
    const u32 eligible=q_model_range(codes,m*(k*5/8));
    const u32 alias = (eligible ? QWEN_READ : 1u)<<30;
#endif
    for(u32 i=0;i<12;i++){
      if(jobs->bundles[i]!=m/192) return 12;
      u32 *u=q_uniforms[i];
      u[0]=blocks;
      u[1]=q_shared(result+16*i);
#ifdef QWEN_READ
      u[2]=alias | (u32)(codes+64*i);
#else
      u[2]=q_shared(codes+64*i);
#endif
#ifdef QWEN_ROW_STAGE
      u[3]=q_shared(row_dot ? q_input+QRowOffset : raw);
#else
      u[3]=q_shared(q_input);
#endif
      u[4]=k/32;
      u[5]=m*4;
#ifdef QWEN_LEX
      if(lexical)u[2]=(u[2]&0xc0000000u) | (u32)(codes+16*i*QLexRow);
#endif
#ifdef QWEN_ROW_WIDE
      if(slots==8)u[0]=m/1536;
#ifdef QWEN_WARM_SPAN
      if(slots==8 && n==2) {
        // The paired, prepared input has 66 floats/group. A vector
        // must start at or before 50, a single word can start at 64.
        const u32 off=QWEN_WARM_SPAN==16 && i%5==4 ? 50u : 16*(i%5);
        u[6]=q_shared(q_input+QRowOffset+off);
      }
#endif
#ifdef QWEN_WARM_DOWN
      if(slots==4 && row_job && n==2)u[6]=(i%5==4)?200:64*(i%5);
#endif
#ifdef QWEN_CLUSTER
      if(slots==8) {
        u[2]=alias | (u32)(codes+q_cluster_offset(i));
        u[6]=QClusterStep;
        u[7]=QClusterPanel-QClusterRun;
      }
#endif
#elif defined(QWEN_LATCH_octave)
      if(row_job && m==4608 && k==896){
        u[0]=3;
        u[6]=u[2]+768*896*5/8;
      }
#endif
#ifdef QWEN_LATCH_warm
      // 12 workers cover 66 floats. Keep the last 16-lane request in range.
      if(row_job)u[6]=(i%5==4)?200:64*(i%5);
#endif
#ifdef QWEN_FACTORS
      if(factors)u[6]=q_shared(factors+64*i);
#endif
#ifdef QWEN_EIGHT
      if(adjacent){
        u[0]=3;
        u[6]=u[2]+768*896*5/8;
      }
#endif
    }
    row=m;
  } else
#endif
  for (u32 i=0;i<workers;i++) {
    u32 *u = q_uniforms[i];
    u[0] = jobs ? jobs->bundles[i] : m / QWorkers / 16;
    if (!u[0] || u[0] > (m-row)/16) return 12;
    u[1] = q_shared(result + row);
    if (!tail) u[2] = q_shared(codes + row*pitch);
    u[3] = q_shared(scales + row*stride);
    u[4] = q_shared(raw);
    u[5] = pitch;
    u[6] = 4*stride;
    u[7] = n;
    u[8] = 4*k;
    u[9] = 4*m;
    u[10] = stride;
    u[11] = group/32;
    u[12] = (k-(stride-1)*group)/32;
    u[13] = 16*pitch;
    u[14] = 64*stride;
#ifdef SARA_DIRECT
    if (tail) {
      // Only the worker that contains the split changes base. Workers
      // entirely in the second span begin at their own tail address.
      u32 step = k*8, first = row*(k/2), end = first + u[0]*step;
      u[2] = first < head_bytes ? q_shared(codes + first) :
                                   q_shared(tail + (first-head_bytes));
      u[5] = 4;
      u[13] = step;
      u[15] = u[16] = 0;
#ifdef SARA_PAIR_Q4
      if (paired) {
#ifdef SARA_QUAD_Q4
        const u32 width = third ? 3 : quad ? 4 : 2;
#else
        const u32 width = 2;
#endif
        u[7] = (n+width-1)/width;
        u[8] = 4*width*k;
        u[9] = 4*width*m;
        u[17] = 4*m;
      }
#endif
#ifdef QWEN_FAST
      // Four adjacent workers read the same 64-row strip. The next
      // group's scales sit immediately after four 256-byte code spans.
#ifdef QWEN_HALF
      if (k%64) return 12;
#endif
      if (!jobs || workers%4 || group!=32 || k<64 || head_bytes!=m*k/2 ||
          u[0]!=jobs->bundles[i & ~3u]) return 12;
      u32 lane=i%4, r=row-lane*16*u[0];
      if (r%64 || r+64*u[0]>m) return 12;
      u[1]=q_shared(result+r+lane*16);
#if defined(QWEN_SUFFIX_READ) && (QWEN_SUFFIX_READ & 2)
      u[2]=tail_alias | (u32)(codes+r*(k*5/8)+lane*64);
#else
      u[2]=q_shared(codes+r*(k*5/8)+lane*64);
#endif
      u[3]=u[2]+1024;
      u[6]=4;
#ifdef QWEN_FRINGE
      if(workers==8 && n==1 && m==128 && k==4864 && !planes && input_stride==k)
        u[6]=0;
#endif
#ifdef QWEN_RAW_HEAD
      if (raw_head) u[6]=0;
#endif
      u[13]=u[14]=k*40;
#ifdef QWEN_EDGE_HINT
      if(workers==8 && n==2 && m==128 && k==4864 && !planes) {
        const u32 off=(i*QWEN_EDGE_HINT)%256;
        u[18]=q_shared(raw+64+off/4);
      }
#endif
#ifdef QWEN_PLANE
      if (planes) {
        if (u[0]!=m/192 || k<64) return 12;
        u[1]=q_shared(result+16*i);
        u[2]=q_shared(codes+64*i);
        if(n<=2 || third) {
          u[0]=slots==6?m/1152:slots==3?m/576:m/768;
          u[3]=q_shared(q_input);
          u[4]=k/32;
          u[5]=m*4;
#ifdef QWEN_EIGHT
          if(adjacent){
            u[0]=3;
            u[6]=u[2]+768*896*5/8;
          }
#endif
          row+=m/12;
          continue;
        }
        u[3]=u[2]+3072*slots;
        u[6]=k*120*slots-768*(slots-1);
        u[13]=u[14]=768;
#ifdef QWEN_LEX
        if(lexical)q_lex_prefill(u,q_shared(codes+16*i*QLexRow));
#endif
#ifdef QWEN_CLUSTER
        if(slots==8) {
          u[2]=q_shared(codes+q_cluster_offset(i));
          u[3]=u[2]+32*QClusterStep;
          u[6]=QClusterPanel-7*QClusterStep;
          u[13]=u[14]=QClusterStep;
          u[18]=8*QClusterStep;
          u[19]=40*QClusterStep;
          u[20]=16*QClusterStep;
        }
#endif
#ifdef QWEN_FETCH_linear
        if(slots==1) {
          u[6]=k*480-3*15360;
          u[13]=u[14]=15360;
        }
#endif
      }
#endif
#ifdef QWEN_SCAN
      if (scan_width) {
        if (n!=1 || workers!=12 || scan_width>12 || 12%scan_width || m%192) return 12;
        lane=i%scan_width;
        r=row-lane*16*u[0];
        if (r%(16*scan_width) || r+16*scan_width*u[0]>m) return 12;
        u32 step=scan_width*64;
#ifdef QWEN_BANK
        if (m%768 || u[0]!=m/192 || reuse_input) return 12;
        u[0]=m/768;
        u[1]=q_shared(result+r+lane*16);
        u[2]=q_shared(codes+r*(k*5/8)+lane*64);
        u[3]=q_shared(q_input);
        u[4]=step;
        u[5]=step*4;
        u[6]=k/32;
        u[7]=0xc0000000u|(step-64);
#else
        u[1]=q_shared(result+r+lane*16);
        u[2]=q_shared(codes+r*(k*5/8)+lane*64);
        u[3]=u[2]+4*step;
        u[6]=step;
        u[7]=5*step;
        u[8]=2*step;
        u[9]=4*step;
        u[11]=0xc0000000u|(step-64);
#endif
      }
#endif
#endif
      if (first < head_bytes && head_bytes < end) {
        u[15] = (end-head_bytes)/step;
        u[16] = q_shared(tail) - (q_shared(codes) + head_bytes);
      }
    }
#endif
#ifdef QWEN_BANK
    if (scan_width) { row += 64*u[0]; continue; }
#endif
    row += 16*u[0];
  }
  if (row != m) return 12;
#ifdef QWEN_FAST
  q_poison(result,m*n);
#else
  for (u32 i=0;i<m*n;i++) result[i] = __builtin_nanf("");
#endif
  q_publish();
#ifdef QWEN_PLANE
#ifdef QWEN_FACTORS
  if(factors){
    ++q_fused;
    q_start(n==1?q_factor1:q_factor2,workers);
    return 0;
  }
#endif
#ifdef QWEN_PACKED8
  if(mixed){
    q_start(q_mixed8,workers);
    return 0;
  }
#endif
#ifdef QWEN_DEPTH3
  if(third){
    q_start(planes?q_flow3:q_burst3,workers);
    return 0;
  }
#endif
#ifdef QWEN_END
  if(packed_end){
    q_start(n==1?q_end1:q_end2,workers);
    return 0;
  }
#endif
  if(planes){
#ifdef QWEN_LEX
    if(lexical){
      q_start(n==1?q_lex1:n==2?q_lex2:quad?q_lexquad:q_lexpair,workers);
      return 0;
    }
#endif
#ifdef QWEN_ROW_WIDE
    if(slots==8) {
      q_start(n==1?q_span1:n==2?q_span2:quad?q_spanquad:q_spanpair,workers);
      return 0;
    }
#endif
#ifdef QWEN_ROW
    if(row_job) {
#if defined(QWEN_LATCH_octave) && !defined(QWEN_ROW_WIDE)
      if(m==4608 && k==896){
        q_start(q_octave2,workers);
        return 0;
      }
#endif
#ifdef QWEN_FETCH_oct
      if(m==4608 && k==896) {
        q_start(n==1?q_oct1:q_oct2,workers);
        return 0;
      }
#endif
      q_start(n==1?q_row1:q_row2,workers);
      return 0;
    }
#ifdef QWEN_ROW192
    if(slots==1) {
      q_start(quad?q_contquad:q_contpair,workers);
      return 0;
    }
#endif
#endif
#ifdef QWEN_EIGHT
    if(adjacent){
      q_start(n==1?q_eight1:q_eight2,workers);
      return 0;
    }
#endif
#ifdef QWEN_THREE
    if(slots==3) {
      q_start(n==1?q_three1:n==2?q_three2:quad?q_threequad:q_threepair,workers);
      return 0;
    }
#endif
#ifdef QWEN_SIX
    if(slots==6) {
      q_start(n==1?q_six1:n==2?q_six2:quad?q_sixquad:q_sixpair,workers);
      return 0;
    }
#endif
#ifdef QWEN_AHEAD8
    if(n==1 && slots==4 && m==768 && k==4864){
      q_start(q_ahead8,workers);
      return 0;
    }
#endif
    q_start(n==1?q_plane1:n==2?q_plane2:quad?q_planequad:q_planepair,workers);
    return 0;
  }
#endif
#ifdef QWEN_TWO
  if (n==2) { q_start(q_code4_two,workers); return 0; }
#endif
#ifdef QWEN_SCAN
  if (scan_width) { q_start(q_code4_scan,workers); return 0; }
#endif
#ifdef SARA_QUAD_Q4
  if (quad) {
    q_start(q_code4_quad,workers);
    return 0;
  }
#endif
#ifdef QWEN_EDGE2
#ifdef QWEN_FRINGE
  // One strip per worker. No actual jump from gate to up, even for
  // the eighth worker. Leave the raw layout for other projections alone.
  if(tail && jobs && workers==8 && n==1 && m==128 && k==4864 &&
     group==32 && input_stride==k && head_bytes==m*k/2) {
    q_start(q_cross1,workers);
    return 0;
  }
#endif
#ifdef QWEN_RAW_HEAD
  // The two-position raw projection has the same four accumulation
  // chains as edge2. Clear the cross-panel jump in the descriptor:
  // every 64-row strip here is contiguous, including the second one.
  if (raw_head) {
    q_start(q_cross2,workers);
    return 0;
  }
#endif
  // Exactly one 16-row bundle per worker. No crossing, reshaping
  // or reuse of the prepared main-row buffer in this raw-input job.
  if(tail && jobs && workers==8 && n==2 && m==128 && k==4864 &&
     group==32 && input_stride==k && head_bytes==m*k/2) {
#ifdef QWEN_EDGE_HINT
    q_start(q_hint2,workers);
#else
    q_start(q_cross2,workers);
#endif
    return 0;
  }
#endif
#ifdef SARA_PAIR_Q4
  q_start(paired ? q_code4_pair : tail ? q_code4 : q_code,workers);
#elif defined(SARA_DIRECT)
  q_start(tail ? q_code4 : q_code,workers);
#else
  q_start(q_code,workers);
#endif
  return 0;
}
#ifdef QWEN_TWIN
// Each bundle alternates four gate slots with four up slots. The two
// matrices keep their regular QW41 layout, only the output interleaves.
u32 hal_q_twin(const byte *g,const byte *u,const float *x,u32 n,u32 blocks,u32 reuse) {
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !n || n>2 || !blocks || blocks>6 ||
      (((u32)g | (u32)u) & 63)) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
  const u32 m=1536*blocks;
  q_prepare_input(q_input,x,n,896,896,n==2,0,reuse);
  q_previous_input_type=0;
  for (u32 i=0;i<12;i++) {
    u32 *v=q_uniforms[i];
    v[0]=blocks;
    v[1]=q_shared(q_result+16*i);
    v[2]=q_shared(g+64*i);
    v[3]=q_shared(q_input);
    v[4]=896/32;
    v[5]=m*4;
    v[6]=q_shared(u+64*i);
  }
  for (u32 i=0;i<m*n;i++) q_result[i]=__builtin_nanf("");
  q_publish();
  q_start(n==1?q_twin1:q_twin2,12);
  return 0;
}
#endif
#ifdef QWEN_CROSS
// Eight 64-row strips, 4 workers per strip: GGG / GUU / UU.
// Jump only once, after the middle group's first strip. The two
// buffers need not be contiguous, and neither gets copied.
#ifdef QWEN_PHASES
static u32 q_cross_submitted,q_cross_packed;
void hal_q_cross_stamps(u32 *dest) {
  dest[0]=q_cross_submitted;
  dest[1]=q_cross_packed;
}
#endif
u32 hal_q_cross(const byte *gate,const byte *up,const float *x,u32 n) {
  enum { k=896, m=512, strip=k*40 };
  if (q_error) return q_error;
#ifdef QWEN_DEPTH3
  const int third=q_verify_three && n==3;
#else
  const int third=0;
#endif
  if (!q_initialized || q_pending || !n || (n>2 && !third) ||
      (((u32)gate | (u32)up) & 63)) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
  const float *raw=q_input;
#ifdef QWEN_BORROW_ONE
  if(q_borrow_single(x,n,k)) raw=x;
  else
#endif
  q_prepare_input(q_input,x,n,k,k,n>1,0,0);
  q_previous_input_type=0;
#if defined(QWEN_SUFFIX_READ) && (QWEN_SUFFIX_READ & 1)
  const u32 alias=q_pair_alias(gate,up,n);
#else
  const u32 alias=0x40000000u;
#endif
  for (u32 i=0;i<12;i++) {
    u32 *u=q_uniforms[i], group=i/4, lane=i%4;
    u[0]=group==2?2:3;
    u[1]=q_shared(q_result+group*192+lane*16);
    u[2]=alias | (u32)((group==2?up+2*strip:gate+group*3*strip)+lane*64);
    u[3]=u[2]+1024;
    u[4]=q_shared(raw);
    u[5]=4;
    u[6]=group==1?q_shared(up)-q_shared(gate)-4*strip:0;
    u[7]=1;
    u[8]=k*(third?12:8);
    u[9]=m*(third?12:8);
    u[10]=k/32;
    u[11]=u[12]=1;
    u[13]=u[14]=strip;
    u[15]=u[16]=0;
    u[17]=m*4;
  }
  q_fill_result(q_result,n*m);
  q_publish();
#ifdef QWEN_DEPTH3
  if(third) q_start(q_cross3,12);
  else
#endif
  q_start(n==1?q_cross1:q_cross2,12);
#ifdef QWEN_PHASES
  q_cross_submitted=NOW;
#endif
#ifdef QWEN_ROW_STAGE
  if((QWEN_ROW & n)
#ifdef QWEN_CONDENSE
     || n==1
#endif
     ) q_row_prepare(x,k,n);
  else q_raw_tag(x,n,k,k);
#endif
#ifdef QWEN_PHASES
  q_cross_packed=NOW;
#endif
  return hal_q_wait();
}
#endif
#ifdef QWEN_SPILL
// Two positions, down[768..896, 0..4864]. One job consumes the raw
// stream. The ARM can prepare the 768-row panel while this is pending.
u32 hal_q_spill(const byte *codes,const float *x) {
  enum { k=4864, m=128, prefix=104, suffix=48, strip=40*k, bank=2048,
         end=bank+suffix*2*m };
  _Static_assert((prefix+suffix)*32==k && end<=QRows*QBatch &&
                 bank>=2*768 && suffix%4==0,"spill ranges");
  if (q_error) return q_error;
#ifdef QWEN_SPILL8
  // Sixteen horizontal vectors require a verified 1 KiB user allocation.
  if(q_spill_vpm<4) return 12;
#endif
  if (!q_initialized || q_pending || !x || ((u32)x & 3) ||
      ((u32)codes & 63) || !q_model_range(codes,m*k*5/8)) return 12;
#if defined(QWEN_SUFFIX_READ) && (QWEN_SUFFIX_READ & 2)
  const u32 alias=(u32)QWEN_READ<<30;
#else
  const u32 alias=0x40000000u;
#endif
  q_prepare_input(q_input,x,2,k,k,1,0,0);
  q_raw_tag(x,2,k,k);
  q_previous_input_type=0;
  for (u32 i=0;i<12;i++) {
    // First 8 workers accumulate 16 rows. Last 4 emit two bundles,
    // separated by 64 rows. There is no reassociation of partial sums.
    u32 *u=q_uniforms[i], side=i>=8;
    u[0]=side?2:1;
    u[1]=q_shared(q_result+(side?bank+16*(i-8)*suffix*2:16*i));
    u[2]=alias | (u32)(codes+(side?prefix*1280:i/4*strip)+64*(i%4));
    u[3]=u[2]+1024;
    u[4]=q_shared(q_input+(side?prefix*32*2:0));
    u[5]=4;
    u[6]=0;
    u[7]=1;
    u[8]=8*k;
    u[9]=8*m;
    u[10]=side?suffix:prefix;
    u[11]=u[12]=1;
    u[13]=u[14]=strip;
    u[15]=u[16]=0;
    u[17]=4*m;
  }
  q_poison(q_result,2*m);
  q_poison(q_result+bank,end-bank);
  q_publish();
  q_start(q_spill2,12);
  return 0;
}
#endif
#ifdef QWEN_SPLIT
// Reuse the raw input of the 768-row call that just completed. Each
// stripe has 64 rows x (k/32) groups, four Q4 words and one scale.
// With two slots instead of four, two workers share the same stripe.
u32 hal_q_split(const byte *tail,u32 n,u32 k) {
  if(q_error) return q_error;
  if(!q_initialized || q_pending || !n || n>2 || ((u32)tail & 63) ||
     (k!=4864 && k!=896) || q_previous_input_type!=0) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
#ifdef QWEN_SHORT
  enum { parts=3, workers_per_strip=2 };
#else
  enum { parts=6, workers_per_strip=1 };
#endif
  u32 groups=k/32, start=0;
  for(u32 j=0;j<parts;j++){
    u32 len=groups/parts+(j<groups%parts);
    for(u32 side=0;side<2;side++){
      for(u32 half=0;half<workers_per_strip;half++) {
        u32 i=(2*j+side)*workers_per_strip+half, *u=q_uniforms[i];
        u[0]=1;
        u[1]=q_shared(q_result+64*(2*j+side)+16*half);
        u[2]=q_shared(tail+(side*groups+start)*1280+64*half);
        u[3]=q_shared(q_input+start*32*n);
        u[4]=len;
        u[5]=parts*128*4;
      }
    }
    start+=len;
  }
  for(u32 i=0;i<n*parts*128;i++) q_result[i]=__builtin_nanf("");
  q_publish();
  q_start(n==1?q_split1:q_split2,12);
  return hal_q_wait();
}
#endif
#ifdef QWEN_FIVE
// A single 768-row plane and two remaining 64-row stripes for down.
// The padded control duplicates the first stripe. In mixed mode only
// workers 0..7 read a fifth slot and all 896 outputs are live.
u32 hal_q_five(const byte *codes,const float *x,u32 n) {
  const u32 k=4864;
#ifdef QWEN_MIXED_FIVE
  const u32 rows=896;
#else
  const u32 rows=960;
#endif
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !n || n>2 || ((u32)codes & 63)) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
  q_prepare_input(q_input,x,n,k,k,n==2,0,0);
  q_previous_input_type=0;
  for (u32 i=0; i<12; ++i) {
    u32 *u=q_uniforms[i];
    u[0]=1;
    u[1]=q_shared(q_result+16*i);
    u[2]=q_shared(codes+64*i);
    u[3]=q_shared(q_input);
    u[4]=k/32;
    u[5]=rows*4;
    u[6]=q_shared(codes+(768+(i/4%2)*64)*k*5/8+(i%4)*64);
  }
  for (u32 i=0;i<n*rows;i++) q_result[i]=__builtin_nanf("");
  q_publish();
  q_start(n==1?q_five1:q_five2,12);
  return hal_q_wait();
}
#endif
#ifdef QWEN_RANK
#if defined(QWEN_READ_RANK) || defined(QWEN_READ_PICKED)
// Restrict the alternative bus alias to the immutable QW41 embedding.
// The projected 128-column index and the address table are CPU-owned.
static inline u32 q_vocab_alias(const byte *codes,u32 k) {
  extern unsigned char __model_start[];
  return ((k==896 && (u32)codes==(u32)__model_start+64 &&
           q_model_range(codes,151936*560)) ? QWEN_READ : 1u)<<30;
}
#endif
// Read the entire panel prefix of the embedding, reduce to two scores
// and stripe indexes per lane, then one sticky non-finite flag per lane.
// The short unpanelled suffix stays on the normal checked output path.
static u32 q_rank_run(const byte *codes, const float *x, u32 m, u32 n, u32 k) {
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !m || m%768 || m>149760 ||
      !n || n>2 || ((u32)codes & 63)) return 12;
  #ifdef QWEN_PING
  q_bank=0;
  #endif
  q_prepare_input(q_input, x, n, k, k, n==2, 0, 0);
  q_previous_input_type=0;
#ifdef QWEN_LEX
  const int lexical=q_lex_panel(codes,m,k);
#endif
#ifdef QWEN_READ_RANK
  const u32 alias=q_vocab_alias(codes,k);
#endif
  for (u32 i=0; i<12; i++) {
    u32 *u=q_uniforms[i];
    u[0]=m/768;
    u[1]=q_shared(q_result+16*i);
#ifdef QWEN_READ_RANK
    u[2]=alias | (u32)(codes+64*i);
#else
    u[2]=q_shared(codes+64*i);
#endif
    u[3]=q_shared(q_input);
    u[4]=k/32;
    u[5]=m*4;
#ifdef QWEN_LEX
    if(lexical)u[2]=(u[2]&0xc0000000u) | (u32)(codes+16*i*QLexRow);
#endif
  }
  q_fill_result(q_result,192*(4*n+1));
  q_publish();
#ifdef QWEN_LEX
  if(lexical){
    q_start(n==1?q_lexrank1:q_lexrank2,12);
    return hal_q_wait();
  }
#endif
  q_start(n==1?q_rank1:q_rank2,12);
  return hal_q_wait();
}
u32 hal_q_rank(const byte *codes, const float *x, u32 m, u32 n) {
  return q_rank_run(codes,x,m,n,896);
}
#ifdef QWEN_RESCUE
#ifdef QWEN_MAP
u32 hal_q_map(const float *weights,const float *x,u32 n) {
  if (q_error) return q_error;
  if (!q_initialized || q_pending || ((u32)weights & 63) || !n || n>2) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
  q_prepare_input(q_input,x,n,896,896,n==2,0,0);
  q_previous_input_type=0;
  for(u32 i=0;i<8;i++) {
    u32 *u=q_uniforms[i];
    u[0]=q_shared(weights+16*i);
    u[1]=q_shared(q_result+16*i);
    u[2]=896/8-1;
    u[3]=q_shared(q_input);
  }
  q_fill_result(q_result,128*n);
  q_publish();
  q_start(n==1?q_map1:q_map2,8);
  return hal_q_wait();
}
#endif
u32 hal_q_probe(const byte *codes, const float *x, u32 m, u32 n) {
  return q_rank_run(codes,x,m,n,128);
}
// Job-owned address tables. Never publish pointers supplied by the host.
u32 hal_q_gather(const byte *codes, const float *x, const u32 *ids) {
  if (q_error) return q_error;
  if (!q_initialized || q_pending || ((u32)codes & 63)) return 12;
#ifdef QWEN_READ_PICKED
  const u32 alias=q_vocab_alias(codes,896);
#endif
#ifdef QWEN_LEX
  if(!q_lex_panel(codes,149760,896))return 12;
#endif
  for (u32 j=0; j<192; j++) {
    const u32 r=ids[j];
    if (r>=151665) return 12;
#ifdef QWEN_LEX
    if (r<149760) {
      const byte *row=codes+q_lex_offset(r);
#ifdef QWEN_READ_PICKED
      q_addresses[0][j]=alias | (u32)row;
#else
      q_addresses[0][j]=q_shared(row);
#endif
      q_addresses[1][j]=16;
      continue;
    }
#endif
    const u32 pitch=r<149760 ? 768 : 64;
    const u32 local=r%pitch;
#ifdef QWEN_READ_PICKED
    q_addresses[0][j]=alias | (u32)(codes+(r-local)*560+4*local);
#else
    q_addresses[0][j]=q_shared(codes+(r-local)*560+4*local);
#endif
    q_addresses[1][j]=pitch*4;
  }
  #ifdef QWEN_PING
  q_bank=0;
  #endif
  q_prepare_input(q_input,x,1,896,896,0,0,0);
  q_previous_input_type=0;
  for(u32 i=0; i<12; i++) {
    u32 *u=q_uniforms[i];
    u[0]=1;
    u[1]=q_shared(q_result+16*i);
    u[2]=q_shared(q_addresses[0]+16*i);
    u[3]=q_shared(q_addresses[1]+16*i);
    u[4]=q_shared(q_input);
    u[5]=4;
    u[6]=u[7]=u[8]=u[9]=0;
    u[10]=896/32;
    u[11]=0xc0000000u;
  }
  q_fill_result(q_result,192);
  q_publish();
  q_start(q_gather,12);
  return hal_q_wait();
}
#endif
#endif
u32 hal_q_submit(const byte *codes, const float *scales, const float *x,
                 u32 m, u32 k, u32 group, u32 n, u32 input_stride) {
  return q_submit(codes, scales, x, m, k, group, n, input_stride, k, 0, 0, 0);
}
#ifdef SARA_PITCH
u32 hal_q_submit_pitched(const byte *codes, const float *scales, const float *x,
                         u32 m, u32 k, u32 group, u32 n, u32 input_stride, u32 pitch) {
  return q_submit(codes, scales, x, m, k, group, n, input_stride, pitch, 0, 0, 0);
}
#endif
#ifdef SARA_DIRECT
u32 hal_q_submit_direct(const byte *head, const byte *tail, u32 head_bytes,
                        const float *scales, const float *x, u32 m, u32 k,
                        u32 group, u32 n, u32 input_stride, const struct QJobs *jobs) {
  if (!head || !tail || !jobs) return 12;
  return q_submit(head, scales, x, m, k, group, n, input_stride, k, tail, head_bytes, jobs);
}
#endif
const float *hal_q_output(u32 elements) {
  if (q_error || q_pending || elements > QRows*QBatch) return 0;
  QV3D(0x020) = BIT(2);
  drain();
  float *out=q_result;
#ifdef QWEN_PING
  if (q_bank) {
    if (q_bank>2 || elements>QBankSize) return 0;
    out+=(q_bank-1)*QBankSize;
  }
#endif
  discard(out, elements*4);
  return out;
}

#if defined(QWEN_PREFIX) || defined(QWEN_SOLO)
#include "qprefix.h"
#endif

#ifdef QWEN_IMUL
static const u32 QALIGN q_imul[]={
#include "gemv4qwenimul.inc"
};
static u32 q_observed[4];
u32 hal_q_observed(u32 i) { return i<4 ? q_observed[i] : 0; }
u32 hal_q_imul(void) {
  if(!q_initialized || q_pending || q_error) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
  clean(q_imul,sizeof q_imul);
  for(u32 i=0;i<64;i++) q_result[i]=__builtin_nanf("");
  q_uniforms[0][0]=q_shared(q_result);
  q_publish();
  q_start(q_imul,1);
  if(hal_q_wait()) return q_error;
  const float *f=hal_q_output(64);
  if(!f) return 13;
  for(u32 i=0;i<64;i++){
    u32 bits;
    __builtin_memcpy(&bits,f+i,4);
    if(!(i%16)) q_observed[i/16]=bits;
    if(bits!=q_observed[i/16] || bits==0x7fc00000u) return 15;
  }
  return 0;
}
#endif

#ifdef QWEN_ONLINE
// At most 28 query heads. A job reads the first (past+row+1)
// entries, even when the following token is already in the KV cache.
u32 hal_q_attention(const float *q, const unsigned short *k,
                    const unsigned short *v, u32 past, u32 n, u32 split) {
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !n || n>2 || past>4096-n ||
      (((u32)q|(u32)k|(u32)v)&3)) return 12;
#ifdef QWEN_PING
  q_bank=0;
#endif
#ifdef QWEN_SHARE_KV
  // Three adjacent pairs and a single per KV group unless a pair
  // of query positions can share a three-head job (below).
  if (split) return 12;
#ifdef QWEN_ATTN_FAN
#if !defined(QWEN_TRIO) || (QWEN_ATTN_FAN != 10 && QWEN_ATTN_FAN != 12)
#error Invalid single attention fan-out
#endif
  const u32 workers=n==1?QWEN_ATTN_FAN:12;
#else
  const u32 pairs=6*n;
  const u32 workers=n==1?8:12;
#endif
  for (u32 i=0;i<workers;i++) {
    u32 *u=q_uniforms[i];
#ifdef QWEN_TRIO
    // With two query positions all 12 workers can stay inside a KV
    // group: three workers per group, owning heads 0..2, 3..4, 5..6.
    // Reorder whole descriptors. The causal length and destinations
    // always come from the logical job, never from dispatch order.
#ifdef QWEN_ATTN_ORDER
#if QWEN_ATTN_ORDER == 1
    static const byte order[]={0,3,6,9,1,2,4,5,7,8,10,11};
#elif QWEN_ATTN_ORDER == 2
    static const byte order[]={1,2,4,5,7,8,10,11,0,3,6,9};
#elif QWEN_ATTN_ORDER == 3
    static const byte order[]={0,6,1,7,2,8,3,9,4,10,5,11};
#else
#error Unknown attention order
#endif
    const u32 job=order[i];
#else
    const u32 job=i;
#endif
    const u32 slot=job%3;
    *u++=n==2 && slot==0;
    if (n==2) {
      const u32 group=job/3, row=group/2;
      const u32 h=7*(group%2)+(slot ? 1+2*slot : 0);
      if (slot) *u++=1; // pair with no trailing single
      *u++=past+1+row;
      *u++=q_shared(q+1152*row+64*h);
      *u++=q_shared(k+4096*64*(group%2));
      *u++=q_shared(v+4096*64*(group%2));
      *u++=q_shared(q_result+896*row+64*h);
      if (slot) *u++=0;
      continue;
    }
#endif
#ifdef QWEN_ATTN_FAN
    // Single position only. Pair the first consecutive heads of each
    // group and dispatch the remaining heads as separate complete jobs.
    // Neither a K/V group nor a temporal prefix is split across a head.
    enum { per=7-QWEN_ATTN_FAN/2, single=7-2*per };
    const u32 duo=i<2*per, j=duo?i:i-2*per;
    const u32 group=duo?j/per:j/single;
    const u32 h=7*group+(duo?2*(j%per):2*per+j%single);
    *u++=duo;
    if (!duo) *u++=1;
    *u++=past+1;
    *u++=q_shared(q+64*h);
    *u++=q_shared(k+4096*64*group);
    *u++=q_shared(v+4096*64*group);
    *u++=q_shared(q_result+64*h);
    if (duo) *u++=0;
#else
    *u++=i<pairs;
    if(i<pairs) {
      const u32 group=i/3, row=group/2, h=7*(group%2)+2*(i%3);
      *u++=past+1+row;
      *u++=q_shared(q+1152*row+64*h);
      *u++=q_shared(k+4096*64*(group%2));
      *u++=q_shared(v+4096*64*(group%2));
      *u++=q_shared(q_result+896*row+64*h);
      *u++=n==2&&i<4;
    }
    if(i>=pairs || (n==2 && i<4)) {
      const u32 group=n==1?i-pairs:i, row=group/2, h=7*(group%2)+6;
      *u++=1;
      *u++=past+1+row;
      *u++=q_shared(q+1152*row+64*h);
      *u++=q_shared(k+4096*64*(group%2));
      *u++=q_shared(v+4096*64*(group%2));
      *u++=q_shared(q_result+896*row+64*h);
    }
#endif
  }
  const u32 count=n, width=896;
#else
  const u32 workers=12;
#ifndef QWEN_PARTIAL
  if (split) return 12;
#endif
  if (split && past+n<6) return 12;
  const u32 full = 12*n;
  const u32 count = split ? full+workers : 14*n;
  const u32 width = split ? 96 : 64;
  for (u32 i=0;i<workers;i++) {
    u32 *u=q_uniforms[i];
    u[0]=0;
    for (u32 task=i;task<count;task+=workers) {
      // Only the remaining 2 or 4 heads are partitioned. They all
      // belong to the final row, whose complete length is past+n.
      u32 head=task, start=0, end=past+task/14+1;
      if (split && task>=full) {
        const u32 parts=n==1?6:3;
        const u32 group=n==1?i/6:i/3;
        const u32 part=i-group*parts;
        head=full+group;
        start=n==1?part*(past+n)/6:part*(past+n)/3;
        end=n==1?(part+1)*(past+n)/6:(part+1)*(past+n)/3;
      }
      const u32 row=head/14, h=head%14;
      u32 *job=u+1+5*u[0]++;
      job[0]=end-start;
      job[1]=q_shared(q+1152*row+64*h);
      job[2]=q_shared(k+(4096*(h/7)+start)*64);
      job[3]=q_shared(v+(4096*(h/7)+start)*64);
      job[4]=q_shared(q_result+width*task);
    }
  }
#endif
  q_fill_result(q_result,count*width);
  q_publish();
#ifdef QWEN_PARTIAL
  if (split) q_start(q_code_partial,workers);
  else
#endif
    q_start(q_code_attention,workers);
  return hal_q_wait();
}
#endif

// Optional diagnostic. Sample one job under the same exclusive QPU
// ownership as q_start. Leave an already active counter set alone.
#ifdef SARA_STRIDE_PROBE
// VideoCore IV Architecture Guide, Performance Counter Sources.
// Sarashina's standalone probe still has the original six-word ABI.
static const u32 q_sources[] = {16,17,24,25,28,29,
#ifdef QWEN
  13,18,20,21,22,23,26,27,
#endif
};
enum { QPerf = sizeof(q_sources)/sizeof(u32), QPerfMask = (1u << QPerf)-1 };
static u32 q_saved_select[QPerf], q_saved_count[QPerf], q_counting;
void hal_q_count_start(void) { q_count_request=1; }
static void q_count_start(void) {
  if (!q_initialized || q_pending || q_error || QV3D(0x674) != 0) return;
  for (u32 i=0;i<QPerf;i++) {
    q_saved_count[i] = QV3D(0x680 + i*8);
    q_saved_select[i] = QV3D(0x684 + i*8) & 31;
    QV3D(0x684 + i*8) = q_sources[i];
  }
#ifdef QWEN
  q_poll_calls = 0;
#endif
  QV3D(0x670) = QPerfMask;
  QV3D(0x674) = BIT(31) | QPerfMask;
  drain();
  q_counting = 1;
}
u32 hal_q_count_stop(u32 *counts) {
  q_count_request=0;
  if (!q_counting) return 0;
  QV3D(0x674) = 0;
  drain();
  for (u32 i=0;i<QPerf;i++) {
    counts[i] = QV3D(0x680 + i*8);
    QV3D(0x684 + i*8) = q_saved_select[i];
    QV3D(0x680 + i*8) = q_saved_count[i];
  }
  drain();
#ifdef QWEN
  counts[QPerf] = q_poll_calls;
#endif
  q_counting = 0;
  return 1;
}
#endif
