// BCM2835 only. Exclusive use of the V3D scheduler. All DMA buffers occupy
// complete 32-byte ARM1176 cache lines and stay allocated after a timeout.
#define QALIGN __attribute__((aligned(64)))
enum {
  QWorkers = 8,
  QRows = V - 256,
  QFF = F * 2,
  QTile = 16,
  QStride = QRows / QWorkers / QTile * D + 16,
  QHead = 1,
  QGate = 2
};
_Static_assert(D == 96 && QRows == 4096 && QFF == 640 && L == 5,
               "wrong QPU shape");
static const u32 QALIGN qcode[] = {
#include "gemv.inc"
};
static float QALIGN packed[(QRows + L * QFF) / QTile][D][QTile];
static float QALIGN result[QRows];
static u32 QALIGN uniforms[QWorkers][QStride];
static volatile u32 QALIGN mail[16];
static u32 qmask, qactive, qerror, qcalls, qtime, qtest[2][2], qdiff[2];

static inline u32 bus(const volatile void *p) { return (u32)p | 0xc0000000u; }
static inline void drain(void) {
  __asm__ volatile("mcr p15,0,%0,c7,c10,4" ::"r"(0) : "memory");
}
static void clean(const volatile void *p, u32 size) {
  for (u32 k = 0; k < size; k += 32)
    __asm__ volatile("mcr p15,0,%0,c7,c10,1" ::"r"((u32)p + k) : "memory");
}
static void discard(const volatile void *p, u32 size) {
  for (u32 k = 0; k < size; k += 32)
    __asm__ volatile("mcr p15,0,%0,c7,c6,1" ::"r"((u32)p + k) : "memory");
  drain();
}
static int qfail(u32 error) {
  qerror = error;
  qmask = qactive = 0;
  return 0;
}
static int enable_qpu(void) {
  mail[0] = 28;
  mail[1] = 0;
  mail[2] = 0x30012;
  mail[3] = mail[4] = 4;
  mail[5] = 1;
  mail[6] = 0;
  clean(mail, sizeof mail);
  drain();
  u32 start = NOW, req = bus(mail) | 8;
  while (REG(0x2000b8b8) & BIT(31)) {
    usb_poll();
    if (NOW - start > 100000)
      return qfail(1);
  }
  REG(0x2000b8a0) = req;
  do {
    if (!(REG(0x2000b898) & BIT(30)) && REG(0x2000b880) == req) {
      discard(mail, sizeof mail);
      if (mail[1] != BIT(31) || !(mail[4] & BIT(31)) || (mail[4] & 0xffff) < 4)
        return qfail(2);
      if (mail[5])
        return qfail(4);
      return 1;
    }
    usb_poll();
  } while (NOW - start < 300000);
  return qfail(6);
}

#define V3D(off) REG(0x20c00000u + (off))
static u32 qid, qstatus, qfault, qstage;
static int submit(const u32 *code, u32 count) {
  // BCM2835 V3D, same direct queue protocol as Raspberry Pi hello_fft.
  V3D(0xe00) = 0;
  V3D(0xe2c) = 0;
  V3D(0xe30) = ~0u;
  V3D(0x020) = BIT(2);
  V3D(0x024) = 0x0f0f0f0f;
  V3D(0x43c) = BIT(0) | BIT(7) | BIT(8) | BIT(16);
  for (u32 i = 0; i < count; i++) {
    V3D(0x434) = bus(uniforms[i]);
    V3D(0x430) = bus(code);
  }
  drain();
  u32 start = NOW;
  do {
    for (int i = 0; i < 128; i++) {
      qstatus = V3D(0x43c);
      if (((qstatus >> 16) & 255) == count) {
        drain();
        return 1;
      }
    }
    usb_poll();
  } while (NOW - start < 100000);
  qfault = V3D(0xf20);
  return qfail(10);
}

static void pack_rows(int offset, int rows, const float w[][D]) {
  for (int i = 0; i < rows; i += QTile) {
    if (!(i & 127))
      usb_poll();
    for (int j = 0; j < D; j++)
      for (int k = 0; k < QTile; k++)
        packed[(offset + i) / QTile][j][k] = w[i + k][j];
  }
}
static u32 qretries, qbad[2], qindex;
static int reject_path(int ff, u32 error) {
  qbad[ff] = error;
  qmask &= ~(1u << ff);
  qactive &= ~(1u << ff);
  return 0;
}
static int qrun(int offset, int rows, const float *src, float *first,
                float *second) {
  u32 start = NOW;
  int per = rows / QWorkers, tiles = per / QTile;
  for (int i = 0; i < QWorkers; i++) {
    u32 *u = uniforms[i];
    u[0] = tiles;
    // Use the coherent, non-allocating BCM2835 L2 alias for DMA writes.
    u[1] = (u32)(result + i * per) | 0x40000000u;
    u[2] = bus(packed[(offset + i * per) / QTile]);
    for (int j = 0; j < tiles; j++)
      for (int d = 0; d < D; d++) {
        union {
          float f;
          u32 word;
        } bits = {src[d]};
        u[3 + j * D + d] = bits.word;
      }
    clean(u, (3 + tiles * D) * 4);
  }
  for (int attempt = 0; attempt < 3; attempt++) {
    // Mark every destination as unwritten before handing ownership to DMA.
    for (int i = 0; i < rows; i++)
      result[i] = __builtin_nanf("");
    clean(result, rows * 4);
    drain();
    discard(result, rows * 4);
    if (!submit(qcode, QWorkers))
      return 0;
    V3D(0x020) = BIT(2);
    drain();
    discard(result, rows * 4);
    int valid = 1;
    for (int i = 0; i < rows; i++) {
      float v = result[i];
      if (!__builtin_isfinite(v)) {
        qindex = i;
        valid = 0;
        break;
      }
      if (second && i >= F)
        second[i - F] = v;
      else
        first[i] = v;
    }
    if (valid) {
      qcalls++;
      qtime += NOW - start;
      return 1;
    }
    if (attempt < 2)
      qretries++;
  }
  return reject_path(offset != 0, 7);
}

// Compare full vectors, including transfer overhead, before enabling a path.
static int qcheck(int ff, int layer, int trial) {
  const int rows = ff ? QFF : QRows;
  static float reference[QRows], actual[QRows];
  float input[D];
  for (int d = 0; d < D; d++)
    input[d] = ((d * 17 + trial * 11) % 37 - 18) * 0.0625f;
  u32 start = NOW;
  for (int i = 0; i < rows; i++) {
    const float *w =
        ff ? (i < F ? weights.gate[layer][i] : weights.up[layer][i - F])
           : weights.embed[256 + i];
    reference[i] = dot(w, input, D);
    if (!(i & 127))
      usb_poll();
  }
  qtest[ff][0] += NOW - start;
  start = NOW;
  if (!qrun(ff ? QRows + layer * QFF : 0, rows, input, actual, 0))
    return 0;
  qtest[ff][1] += NOW - start;
  int cpu = 0, gpu = 0;
  for (int i = 0; i < rows; i++) {
    float err = __builtin_fabsf(reference[i] - actual[i]);
    if (!(err <= 0.001f * (1 + __builtin_fabsf(reference[i]))))
      return reject_path(ff, 8);
    u32 micro = (u32)(err * 1000000.f);
    if (micro > qdiff[ff])
      qdiff[ff] = micro;
    if (reference[i] > reference[cpu])
      cpu = i;
    if (actual[i] > actual[gpu])
      gpu = i;
  }
  if (!ff && cpu != gpu)
    return reject_path(ff, 9);
  return 1;
}
static void qinit(void) {
  if (!enable_qpu())
    return;
  qid = V3D(0);
  if ((qid & 0xffff) != 0x3356) {
    qfail(11);
    return;
  }
  qstage = 1;
  clean(qcode, sizeof qcode);
  drain();
  // The last three instructions are thread end and its two delay slots.
  if (!submit(qcode + sizeof qcode / sizeof *qcode - 6, 1))
    return;
  qstage = 2;
  pack_rows(0, QRows, weights.embed + 256);
  for (int l = 0; l < L; l++) {
    pack_rows(QRows + l * QFF, F, weights.gate[l]);
    pack_rows(QRows + l * QFF + F, F, weights.up[l]);
  }
  clean(packed, sizeof packed);
  drain();
  qbad[0] = qbad[1] = qretries = qindex = 0;
  for (int ff = 0; ff < 2; ff++) {
    for (int i = 0; i < L; i++) {
      if (!qcheck(ff, i, i)) {
        if (qerror)
          return;
        break;
      }
    }
  }
  qstage = 3;
  for (int i = 0; i < 2; i++)
    if (!qbad[i] && qtest[i][1] < qtest[i][0])
      qmask |= 1u << i;
}

static int install_model(void) {
  if (!upload_valid)
    return 0;
  upload_valid = 0;
  u32 crc = ~0u;
  for (u32 i = 0; i < sizeof staging; i++) {
    crc ^= staging[i];
    for (int k = 0; k < 8; k++)
      crc = (crc >> 1) ^ ((0u - (crc & 1)) & 0xedb88320u);
    if ((i & 3) == 3 && (staging[i] & 127) == 127 && (staging[i - 1] & 128))
      return 0;
    if (!(i & 4095)) {
      usb_poll();
      if (command)
        return 0;
    }
  }
  if (~crc != upload_expected)
    return 0;
  for (u32 i = 0; i < sizeof weights; i++)
    ((byte *)&weights)[i] = staging[i];
  qmask = qactive = qcalls = qtime = 0;
  if (!qerror) {
    for (int i = 0; i < 2; i++) {
      qtest[i][0] = qtest[i][1] = qdiff[i] = 0;
    }
    qinit();
  }
  return 1;
}
