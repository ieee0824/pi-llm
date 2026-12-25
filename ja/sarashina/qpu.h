// BCM2835 V3D direct queue, shared with the ARM using physical addresses.
// No outstanding writes to caller memory: the GPU only writes back to
// q_result. All DMA and uniform storage stays allocated after a timeout.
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
};
static const u32 QALIGN q_code[] = {
#include "gemv.inc"
};
#ifdef SARA_DIRECT
#ifdef QWEN_PLANE
#ifdef QWEN_SIX
static const u32 QALIGN q_six1[]={
#include "gemv4qwensix1.inc"
};
static const u32 QALIGN q_six2[]={
#ifdef QWEN_LOOP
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
#endif
#ifdef QWEN_FIVE
static const u32 QALIGN q_five1[]={
#include "gemv4qwenfive1.inc"
};
static const u32 QALIGN q_five2[]={
#include "gemv4qwenfive2.inc"
};
#endif
static const u32 QALIGN q_plane1[]={
#if defined(QWEN_DUO) && QWEN_DUO == 0
#include "gemv4qwenduo01.inc"
#elif defined(QWEN_DUO) && QWEN_DUO == 1
#include "gemv4qwenduo11.inc"
#elif defined(QWEN_DUO) && QWEN_DUO == 2
#include "gemv4qwenduo21.inc"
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
#if defined(QWEN_TRIO)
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
static u32 q_error, q_initialized, q_pending, q_started, q_status;
static u32 q_previous, q_min_us, q_max_us, q_fault;
#if defined(SARA_STRIDE_PROBE) && defined(QWEN)
static u32 q_poll_calls;
#endif

// The ARM1176 and VC4 can observe different lines if the QPU bypasses
// the shared cache (0xc alias). Use the coherent non-allocating alias for
// every QPU read and write, even on back-to-back jobs using one tile.
static inline u32 q_shared(const volatile void *p) {
  return (u32)p | 0x40000000u;
}
static inline void q_publish(void) {
  // Single ARM core, no interrupts. The current DMA job has finished. A
  // full D clean/invalidate is bounded by cache size, not by tile size.
  __asm__ volatile("mcr p15,0,%0,c7,c14,0" ::"r"(0) : "memory");
  drain();
}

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
static void q_start(const u32 *code, u32 workers) {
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
#if defined(QWEN_FAST) && QW_ORDER == 1
    if (workers==8 || workers==12) {
      const u32 groups = workers / 4;
      idx = i / groups + 4*(i % groups);
    }
#endif
    QV3D(0x434) = q_shared(q_uniforms[idx]);
    QV3D(0x430) = q_shared(code);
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
  // Refuse unknown boards (in particular QEMU's unimplemented V3D).
  if (boost.error || boost.first.v3d == ~0u || !boost.first.v3d) return 1;
  q_error = q_enable();
  if (q_error) return q_error;
  if ((QV3D(0) & 0xffff) != 0x3356) return q_error = 11;
  clean(q_code, sizeof q_code);
#ifdef SARA_DIRECT
  clean(q_code4, sizeof q_code4);
#ifdef QWEN_PLANE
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
#endif
#ifdef QWEN_FIVE
  clean(q_five1,sizeof q_five1);
  clean(q_five2,sizeof q_five2);
#endif
  clean(q_plane1,sizeof q_plane1);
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
#ifdef QWEN_WIDE
  // The existing 16x4096 scratch is sufficient for a single larger
  // output. Retain the tight bounds on all multi-column/pre-fill jobs.
  const int wide = n<=2 && tail && jobs && k==896 && group==32 && m<=15360;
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
    if (!wide || n!=2 || q_bank>2 || m*n>QBankSize) return 12;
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
  const u32 quad = paired && q_use_quad(n);
#else
  const u32 quad = 0;
#endif
#ifdef SARA_INPUT_REUSE
  // Only the direct path has jobs. The group ends before any operation
  // that may overwrite x or the input scratch. Always publish afterwards.
#ifdef QWEN_PLANE
  const int planes=jobs && jobs->panel;
  const u32 slots=planes?jobs->panel:4;
#ifdef QWEN_SIX
  if (slots!=4 && slots!=6) return 12;
#else
  if (slots!=4) return 12;
#endif
  if(planes && (m%(slots*192) || jobs->count!=12 || !tail || group!=32 || input_stride!=k))return 12;
#ifdef QWEN_STREAM
  const u32 input_type=0;
#else
  const u32 input_type=planes && n<=2 ? n:0;
#endif
  const int reuse_input=jobs && jobs->reuse_input && q_previous_input_type==input_type;
  q_previous_input_type=input_type;
#else
  const int reuse_input = jobs && jobs->reuse_input;
#endif
#else
  const int reuse_input = 0;
#endif
#ifdef QWEN_FAST
#ifdef QWEN_PLANE
  if (input_type) {
    if(!reuse_input){
      extern void qw_pack_bank(float*,const float*,u32);
      extern void qw_pack_two(float*,const float*,u32);
      if(n==1) qw_pack_bank(q_input,x,k);
      else qw_pack_two(q_input,x,k);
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
    if (!reuse_input) {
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
  const u32 workers = jobs ? jobs->count : QWorkers;
  if (workers < QWorkers || workers > QMaxWorkers || (!tail && jobs)) return 12;
  u32 row = 0;
  for (u32 i=0;i<workers;i++) {
    u32 *u = q_uniforms[i];
    u[0] = jobs ? jobs->bundles[i] : m / QWorkers / 16;
    if (!u[0] || u[0] > (m-row)/16) return 12;
    u[1] = q_shared(result + row);
    if (!tail) u[2] = q_shared(codes + row*pitch);
    u[3] = q_shared(scales + row*stride);
    u[4] = q_shared(q_input);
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
        const u32 width = quad ? 4 : 2;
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
      u[2]=q_shared(codes+r*(k*5/8)+lane*64);
      u[3]=u[2]+1024;
      u[6]=4;
      u[13]=u[14]=k*40;
#ifdef QWEN_PLANE
      if (planes) {
        if (u[0]!=m/192 || k<64) return 12;
        u[1]=q_shared(result+16*i);
        u[2]=q_shared(codes+64*i);
        if(n<=2) {
          u[0]=slots==6?m/1152:m/768;
          u[3]=q_shared(q_input);
          u[4]=k/32;
          u[5]=m*4;
          row+=m/12;
          continue;
        }
        u[3]=u[2]+3072*slots;
        u[6]=k*120*slots-768*(slots-1);
        u[13]=u[14]=768;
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
  // Poison every output before publishing it. 0xffffffff is a quiet NaN.
  float *dst=result;
  u32 count=m*n;
  static const u32 QALIGN nan_bits[16]={[0 ... 15]=0xffffffffu};
  __asm__ volatile(
      "vldmia %2,{s0-s15}\n"
      "1: vstmia %0!,{s0-s15}\n"
      "subs %1,%1,#16\n"
      "bne 1b" : "+&r"(dst),"+&r"(count)
      : "r"(nan_bits) : "cc","memory","d0","d1","d2","d3","d4","d5","d6","d7");
#else
  for (u32 i=0;i<m*n;i++) result[i] = __builtin_nanf("");
#endif
  q_publish();
#ifdef QWEN_PLANE
  if(planes){
#ifdef QWEN_SIX
    if(slots==6) {
      q_start(n==1?q_six1:n==2?q_six2:quad?q_sixquad:q_sixpair,workers);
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
#ifdef SARA_PAIR_Q4
  q_start(paired ? q_code4_pair : tail ? q_code4 : q_code,workers);
#elif defined(SARA_DIRECT)
  q_start(tail ? q_code4 : q_code,workers);
#else
  q_start(q_code,workers);
#endif
  return 0;
}
#ifdef QWEN_FIVE
// A single 768-row plane and two remaining 64-row stripes for down.
// Workers 8..11 use a duplicate of the first stripe, never a third one.
u32 hal_q_five(const byte *codes,const float *x,u32 n) {
  const u32 k=4864;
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
    u[5]=960*4;
    u[6]=q_shared(codes+(768+(i/4%2)*64)*k*5/8+(i%4)*64);
  }
  for (u32 i=0;i<n*960;i++) q_result[i]=__builtin_nanf("");
  q_publish();
  q_start(n==1?q_five1:q_five2,12);
  return hal_q_wait();
}
#endif
#ifdef QWEN_RANK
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
  for (u32 i=0; i<12; i++) {
    u32 *u=q_uniforms[i];
    u[0]=m/768;
    u[1]=q_shared(q_result+16*i);
    u[2]=q_shared(codes+64*i);
    u[3]=q_shared(q_input);
    u[4]=k/32;
    u[5]=m*4;
  }
  for (u32 i=0;i<192*(4*n+1);i++) q_result[i]=__builtin_nanf("");
  q_publish();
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
  for (u32 i=0;i<128*n;i++) q_result[i]=__builtin_nanf("");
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
  for (u32 j=0; j<192; j++) {
    const u32 r=ids[j];
    if (r>=151665) return 12;
    const u32 pitch=r<149760 ? 768 : 64;
    const u32 local=r%pitch;
    q_addresses[0][j]=q_shared(codes+(r-local)*560+4*local);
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
  for (u32 i=0;i<192;i++) q_result[i]=__builtin_nanf("");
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
  // Three adjacent pairs per KV group. The seventh head uses the
  // single-head path. Output offsets use the original head order.
  if (split) return 12;
  const u32 pairs=6*n;
  const u32 workers=n==1?8:12;
  for (u32 i=0;i<workers;i++) {
    u32 *u=q_uniforms[i];
#ifdef QWEN_TRIO
    // With two query positions all 12 workers can stay inside a KV
    // group: three workers per group, owning heads 0..2, 3..4, 5..6.
    const u32 slot=i%3;
    *u++=n==2 && slot==0;
    if (n==2) {
      const u32 group=i/3, row=group/2;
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
  for (u32 i=0;i<count*width;i++) q_result[i]=__builtin_nanf("");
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
