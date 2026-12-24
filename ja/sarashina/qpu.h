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
#endif
};
static const u32 QALIGN q_code[] = {
#include "gemv.inc"
};
#ifdef SARA_DIRECT
static const u32 QALIGN q_code4[] = {
#ifdef QWEN_FAST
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
#ifdef QWEN_FAST
#include "gemv4qwenquad.inc"
#else
#include "gemv4quad.inc"
#endif
};
#endif
#ifdef SARA_PAIR_Q4
static const u32 QALIGN q_code4_pair[] = {
#ifdef QWEN_FAST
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
static float QALIGN QSCRATCH q_input[QBatch * QCols + 16];
static u32 q_error, q_initialized, q_pending, q_started, q_status;
static u32 q_previous, q_min_us, q_max_us, q_fault;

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
  QV3D(0x024) = 0x0f0f0f0f;
  QV3D(0x43c) = BIT(0) | BIT(7) | BIT(8) | BIT(16);
  drain();
  q_previous = q_min_us = q_max_us = 0;
#ifdef SARA_STRIDE_PROBE
  if (q_count_request) q_count_start();
#endif
  q_pending = workers;
  q_started = NOW;
  for (u32 i=0; i<workers; i++) {
    QV3D(0x434) = q_shared(q_uniforms[i]);
    QV3D(0x430) = q_shared(code);
  }
  drain();
}

u32 hal_q_wait(void) {
  while (q_pending) {
    for (int i=0; i<64 && q_pending; i++) q_poll();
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
#ifdef SARA_PAIR_Q4
  clean(q_code4_pair, sizeof q_code4_pair);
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
#ifdef SARA_PITCH
  // Only row starts of the code matrix move. The scale, input and
  // multiply counts continue to use the number of live coefficients.
  if (pitch < k || pitch > QPitch || pitch % 4 || m > QRows ||
      (pitch != k && (k != 4096 || m > 1280))) return 12;
#endif
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !m || m%128 || m>QRows ||
      !k || k%32 || k>QCols || !group || group%32 || group>QRows ||
      !n || n>QBatch || input_stride<k || input_stride>QStride ||
      m*k>4096*1280 || ((u32)codes & 31) || ((u32)scales & 31)) return 12;
#ifdef SARA_DIRECT
  // Packed lengths are in bytes. A complete bundle is 16 rows of k/2.
  if (tail && (head_bytes > m*k/2 || head_bytes%(8*k) ||
               (((u32)codes | (u32)tail) & 63))) return 12;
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
  const int reuse_input = jobs && jobs->reuse_input;
#else
  const int reuse_input = 0;
#endif
#ifdef QWEN_FAST
  if (n==1) {
    if (!reuse_input) {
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
    u[1] = q_shared(q_result + row);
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
      if (!jobs || workers%4 || group!=32 || k<64 || head_bytes!=m*k/2 ||
          u[0]!=jobs->bundles[i & ~3u]) return 12;
      u32 lane=i%4, r=row-lane*16*u[0];
      if (r%64 || r+64*u[0]>m) return 12;
      u[1]=q_shared(q_result+r+lane*16);
      u[2]=q_shared(codes+r*(k*5/8)+lane*64);
      u[3]=u[2]+1024;
      u[6]=4;
      u[13]=u[14]=k*40;
#endif
      if (first < head_bytes && head_bytes < end) {
        u[15] = (end-head_bytes)/step;
        u[16] = q_shared(tail) - (q_shared(codes) + head_bytes);
      }
    }
#endif
    row += 16*u[0];
  }
  if (row != m) return 12;
#ifdef QWEN_FAST
  // Poison every output before publishing it. 0xffffffff is a quiet NaN.
  float *dst=q_result;
  u32 count=m*n;
  static const u32 QALIGN nan_bits[16]={[0 ... 15]=0xffffffffu};
  __asm__ volatile(
      "vldmia %2,{s0-s15}\n"
      "1: vstmia %0!,{s0-s15}\n"
      "subs %1,%1,#16\n"
      "bne 1b" : "+&r"(dst),"+&r"(count)
      : "r"(nan_bits) : "cc","memory","d0","d1","d2","d3","d4","d5","d6","d7");
#else
  for (u32 i=0;i<m*n;i++) q_result[i] = __builtin_nanf("");
#endif
  q_publish();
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
  discard(q_result, elements*4);
  return q_result;
}

// Optional diagnostic. Sample one job under the same exclusive QPU
// ownership as q_start. Leave an already active counter set alone.
#ifdef SARA_STRIDE_PROBE
static const u32 q_sources[] = {16,17,24,25,28,29};
static u32 q_saved_select[6], q_saved_count[6], q_counting;
void hal_q_count_start(void) { q_count_request=1; }
static void q_count_start(void) {
  if (!q_initialized || q_pending || q_error || QV3D(0x674) != 0) return;
  for (u32 i=0;i<6;i++) {
    q_saved_count[i] = QV3D(0x680 + i*8);
    q_saved_select[i] = QV3D(0x684 + i*8) & 31;
    QV3D(0x684 + i*8) = q_sources[i];
  }
  QV3D(0x670) = 0x3f;
  QV3D(0x674) = BIT(31) | 0x3f;
  drain();
  q_counting = 1;
}
u32 hal_q_count_stop(u32 *counts) {
  q_count_request=0;
  if (!q_counting) return 0;
  QV3D(0x674) = 0;
  drain();
  for (u32 i=0;i<6;i++) {
    counts[i] = QV3D(0x680 + i*8);
    QV3D(0x684 + i*8) = q_saved_select[i];
    QV3D(0x680 + i*8) = q_saved_count[i];
  }
  drain();
  q_counting = 0;
  return 1;
}
#endif
