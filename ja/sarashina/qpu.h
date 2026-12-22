// BCM2835 V3D direct queue, shared with the ARM using physical addresses.
// No outstanding writes to caller memory: the GPU only writes back to
// q_result. All DMA and uniform storage stays allocated after a timeout.
#define QV3D(off) REG(0x20c00000u + (off))
enum { QWorkers = 8, QLimitUs = 4000000, QBatch = 16, QRows = 4096 };
static const u32 QALIGN q_code[] = {
#include "gemv.inc"
};
static volatile u32 QALIGN q_mail[16];
static u32 QALIGN q_uniforms[QWorkers][16];
// The submitted ranges are initialized explicitly. Keep these half-MiB
// scratch buffers out of the uncached pre-USB startup clear.
#ifdef SARA_RECORD
#define QSCRATCH __attribute__((section(".sara_work")))
#else
#define QSCRATCH
#endif
static float QALIGN QSCRATCH q_result[QBatch * QRows];
static float QALIGN QSCRATCH q_input[QBatch * QRows + 16];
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

static void q_start(const u32 *code, u32 workers) {
  QV3D(0xe00) = 0;
  QV3D(0xe2c) = 0;
  QV3D(0xe30) = ~0u;
  QV3D(0x020) = BIT(2);
  QV3D(0x024) = 0x0f0f0f0f;
  QV3D(0x43c) = BIT(0) | BIT(7) | BIT(8) | BIT(16);
  drain();
  q_previous = q_min_us = q_max_us = 0;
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
  drain();
  q_start(q_code + sizeof q_code / sizeof *q_code - 6, 1);
  if (hal_q_wait()) return q_error;
  q_initialized = 1;
  return 0;
}

// Submit one rectangular SFM2 frame. All dimensions are checked here as
// well as in Rust. Scales are rounded once by the same ARM VFP routine.
u32 hal_q_submit(const byte *codes, const float *scales, const float *x,
                 u32 m, u32 k, u32 group, u32 n, u32 input_stride) {
  if (q_error) return q_error;
  if (!q_initialized || q_pending || !m || m%128 || m>QRows ||
      !k || k%32 || k>QRows || !group || group%32 || group>QRows ||
      !n || n>QBatch || input_stride<k || input_stride>4480 ||
      m*k>4096*1280 || ((u32)codes & 31) || ((u32)scales & 31)) return 12;
  const u32 stride = (k+group-1)/group;
  for (u32 a=0; a<n; a++) {
    for (u32 i=0;i<k;i++) q_input[a*k+i] = x[a*input_stride+i];
  }
  for (u32 i=0;i<QWorkers;i++) {
    u32 row = i*(m/QWorkers);
    u32 *u = q_uniforms[i];
    u[0] = m / QWorkers / 16;
    u[1] = q_shared(q_result + row);
    u[2] = q_shared(codes + row*k);
    u[3] = q_shared(scales + row*stride);
    u[4] = q_shared(q_input);
    u[5] = k;
    u[6] = 4*stride;
    u[7] = n;
    u[8] = 4*k;
    u[9] = 4*m;
    u[10] = stride;
    u[11] = group/32;
    u[12] = (k-(stride-1)*group)/32;
    u[13] = 16*k;
    u[14] = 64*stride;
  }
  for (u32 i=0;i<m*n;i++) q_result[i] = __builtin_nanf("");
  q_publish();
  q_start(q_code,QWorkers);
  return 0;
}
const float *hal_q_output(u32 elements) {
  if (q_error || q_pending || elements > QRows*QBatch) return 0;
  QV3D(0x020) = BIT(2);
  drain();
  discard(q_result, elements*4);
  return q_result;
}
