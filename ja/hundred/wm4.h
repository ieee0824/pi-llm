// WM4 v1. Host packing: internal/prepare/{compress,wm4_fmatrix}.go.
// A matrix is either a flat nibble stream, a bitmap plus nonzero nibbles,
// or 32-column groups with optional references to one representative row.
// Only matrix descriptors and the small FP32 tensors are resident separately.
typedef unsigned char WMByte;

static inline unsigned wm_word(const WMByte *p) {
  return p[0] | (unsigned)p[1] << 8 | (unsigned)p[2] << 16 |
         (unsigned)p[3] << 24;
}
static inline int wm_code(unsigned x) {
  return (int)(x & 15u) - (int)((x & 8u) << 1);
}
static inline unsigned wm_count(unsigned x) {
  // ARM1176 has no popcnt; keep the freestanding image free of runtime calls.
  x -= (x >> 1) & 0x55555555u;
  x = (x & 0x33333333u) + ((x >> 2) & 0x33333333u);
  return (((x + (x >> 4)) & 0x0f0f0f0fu) * 0x01010101u) >> 24;
}
static inline unsigned wm_width(unsigned mode) {
  return mode == 3 ? 1 : mode == 4 ? 2 : 4;
}
static inline int wm_delta(unsigned code, unsigned width) {
  if (width == 4)
    return wm_code(code);
  int magnitude = 1 + (int)((code >> 1) & (width - 1));
  return code & 1 ? -magnitude : magnitude;
}

#ifdef ARM_FAST
// Two signed nibbles -> two signed 16-bit lanes for ARMv6 SMLAD.
static unsigned wm_lanes[256];
static inline unsigned wm_pair(int a, int b) {
  return ((unsigned)a & 65535u) | ((unsigned)b << 16);
}
#endif

static int wm_validate(const WMByte *p, const WMByte *end, int rows, int cols,
                       int parents, int rowwise) {
  for (int base = 0; base < parents; ++base) {
    if (!(base & 31))
      usb_poll();
    for (int r = base; r < rows; r += parents) {
      int groups = cols / 32, previous = -1;
      if (rowwise) {
        if (r == base) {
          if (end - p < groups * 17)
            return 0;
          for (int g = 0; g < groups; g++)
            if (p[g] < 1 || p[g] > 18)
              return 0;
          p += groups * 17;
          continue;
        }
        if (p == end || *p > groups)
          return 0;
        groups = *p++;
      }
      for (int j = 0; j < groups; ++j) {
        if (rowwise) {
          if (p == end || *p <= previous || *p >= cols / 32)
            return 0;
          previous = *p++;
        }
        if (p == end)
          return 0;
        unsigned h = *p++, mode = h >> 5, step = h & 31;
        if (step < 1 || step > 18 || mode > 5 || (mode >= 2 && r == base))
          return 0;
        if (mode == 2)
          continue;
        unsigned payload = 16;
        if (mode) {
          if (end - p < 4)
            return 0;
          unsigned k = wm_count(wm_word(p));
          p += 4;
          payload = (k * wm_width(mode) + 7) / 8;
        }
        if ((unsigned)(end - p) < payload)
          return 0;
        p += payload;
      }
    }
  }
  return p == end;
}

typedef struct {
  const WMByte *p, *end;
} WMReader;
static int wm_read_matrix(WMReader *rd, WM4Matrix *m, int rows, int cols,
                          int embedding) {
  const WMByte *p = rd->p, *end = rd->end;
  unsigned n = rows * cols;
  if (end - p < 4 * rows + 4)
    return 0;
  m->scale = (const float *)p;
  p += 4 * rows;
  unsigned h = wm_word(p);
  p += 4;
  m->parents = 0;
  m->mask = 0;
  m->step = 0;
  m->rowwise = h >> 30 == 3;
  if (h & (1u << 30)) {
    unsigned size = h & 0x3fffffffu;
    if (embedding || end - p < 4 || (unsigned)(end - p - 4) < size)
      return 0;
    m->parents = wm_word(p);
    p += 4;
    if (!m->parents || m->parents > (unsigned)rows ||
        !wm_validate(p, p + size, rows, cols, m->parents, m->rowwise))
      return 0;
    m->values = p;
    p += size;
  } else {
    unsigned stored = h & 0x7fffffffu;
    if (stored > n || (unsigned)(end - p) < n / 32)
      return 0;
    m->step = p;
    for (unsigned i = 0; i < n / 32; ++i)
      if (p[i] < 1 || p[i] > 18)
        return 0;
    p += n / 32;
    if (h >> 31) {
      if (embedding || (unsigned)(end - p) < n / 8)
        return 0;
      m->mask = p;
      unsigned count = 0;
      for (unsigned i = 0; i < n / 8; i += 4)
        count += wm_count(wm_word(p + i));
      if (count != stored)
        return 0;
      p += n / 8;
    } else if (stored != n)
      return 0;
    m->values = p;
    if ((unsigned)(end - p) < (stored + 1) / 2)
      return 0;
    p += (stored + 1) / 2;
  }
  unsigned pad = (-(unsigned)(p - rd->p)) & 3;
  if ((unsigned)(end - p) < pad)
    return 0;
  rd->p = p + pad;
  return 1;
}
static int wm_read_float(WMReader *rd, void *dst, unsigned n) {
  if ((unsigned)(rd->end - rd->p) < n)
    return 0;
  for (unsigned i = 0; i < n; ++i)
    ((WMByte *)dst)[i] = rd->p[i];
  rd->p += n;
  return 1;
}

// This list also drives independent host-side reconstruction checks.
#define WM4_FIELDS(FP, MAT)                                                    \
  MAT(embed, V, D, 1);                                                         \
  FP(att);                                                                     \
  for (int i = 0; i < L; ++i) {                                                \
    MAT(q[i], D, D, 0);                                                        \
  }                                                                            \
  for (int i = 0; i < L; ++i) {                                                \
    MAT(out[i], D, D, 0);                                                      \
  }                                                                            \
  FP(ff);                                                                      \
  for (int i = 0; i < L; ++i) {                                                \
    MAT(gate[i], F, D, 0);                                                     \
  }                                                                            \
  for (int i = 0; i < L; ++i) {                                                \
    MAT(down[i], D, F, 0);                                                     \
  }                                                                            \
  for (int i = 0; i < L; ++i) {                                                \
    MAT(up[i], F, D, 0);                                                       \
  }                                                                            \
  FP(final);                                                                   \
  for (int i = 0; i < 2; ++i) {                                                \
    FP(mix[i].pre);                                                            \
    FP(mix[i].router);                                                         \
    FP(mix[i].bias);                                                           \
    FP(mix[i].post);                                                           \
    for (int j = 0; j < CHANNELS; ++j) {                                       \
      MAT(mix[i].proj[j], K, D, 0);                                            \
    }                                                                          \
  }                                                                            \
  FP(kn);                                                                      \
  FP(boundary)

static int wm4_bind(Model *w, const WMByte *p, const WMByte *end) {
  if (end - p < 8 || wm_word(p) != 0x01344d57u || wm_word(p + 4) != F)
    return 0;
#ifdef ARM_FAST
  for (unsigned i = 0; i < 256; ++i)
    wm_lanes[i] = wm_pair(wm_code(i), wm_code(i >> 4));
#endif
  WMReader rd = {p + 8, end};
#define FPFIELD(f)                                                             \
  if (!wm_read_float(&rd, &w->f, sizeof w->f))                                 \
  return 0
#define MATRIXFIELD(f, r, c, e)                                                \
  if (!wm_read_matrix(&rd, &w->f, r, c, e))                                    \
  return 0
  WM4_FIELDS(FPFIELD, MATRIXFIELD);
#undef MATRIXFIELD
#undef FPFIELD
  return rd.p == end;
}

#if defined(__ARM_FEATURE_DOTPROD) && defined(WM4_HOST)
#include <arm_neon.h>
#endif

typedef struct {
  _Alignas(4) signed char x[F];
#ifdef ARM_FAST
  unsigned pairs[F / 2];
#endif
} WMInput;

static inline int wm_dense32(const WMByte *p, const WMInput *a, int col) {
#ifdef ARM_FAST
  int sum = 0;
  for (int j = 0; j < 16; ++j) {
    unsigned pair = wm_lanes[p[j]], x = a->pairs[col / 2 + j];
    __asm__("smlad %0,%1,%2,%3" : "=r"(sum) : "r"(pair), "r"(x), "r"(sum));
  }
  return sum;
#elif defined(__ARM_FEATURE_DOTPROD) && defined(WM4_HOST)
  int8x16x2_t x = vld2q_s8(a->x + col);
  int8x16_t values = vreinterpretq_s8_u8(vld1q_u8(p));
  int8x16_t lo = vshrq_n_s8(vshlq_n_s8(values, 4), 4),
            hi = vshrq_n_s8(values, 4);
  int32x4_t acc = vdotq_s32(vdupq_n_s32(0), lo, x.val[0]);
  return vaddvq_s32(vdotq_s32(acc, hi, x.val[1]));
#else
  int sum = 0;
  for (int j = 0; j < 16; ++j) {
    sum += wm_code(p[j]) * a->x[col + 2 * j];
    sum += wm_code(p[j] >> 4) * a->x[col + 2 * j + 1];
  }
  return sum;
#endif
}

// Consume only present columns. Even/odd nibble state flows across groups
// in the flat bitmap format. Group-adaptive fields always start on a byte.
static inline int wm_sparse(unsigned mask, const WMByte *values, unsigned *bit,
                            unsigned width, const signed char *x) {
  int sum = 0;
  unsigned offset = *bit;
  while (mask) {
    unsigned j = __builtin_ctz(mask);
    unsigned code = values[offset >> 3] >> (offset & 7);
    if (width == 1)
      sum += code & 1 ? -x[j] : x[j];
    else
      sum += wm_delta(code, width) * x[j];
    offset += width;
    mask &= mask - 1;
  }
  *bit = offset;
  return sum;
}

static inline int wm_block(const WMByte **cursor, unsigned mode,
                           const WMInput *a, int col, const int *parent) {
  const WMByte *p = *cursor;
  if (mode == 0) {
    *cursor = p + 16;
    return wm_dense32(p, a, col);
  }
  if (mode == 2)
    return parent[col / 32];
  unsigned mask = wm_word(p), bit = 0;
  int dot = wm_sparse(mask, p + 4, &bit, wm_width(mode), a->x + col);
  *cursor = p + 4 + ((bit + 7) >> 3);
  return mode >= 3 ? dot + parent[col / 32] : dot;
}

static void project4(int rows, int cols, float *dst, const WM4Matrix *m,
                     const float *src) {
  WMInput a;
  float scale = activate8(cols, a.x, src);
#ifdef ARM_FAST
  for (int j = 0; j < cols; j += 2)
    a.pairs[j / 2] = wm_pair(a.x[j], a.x[j + 1]);
#endif
  const WMByte *p = m->values;
  if (!m->parents) {
    unsigned bit = 0, group = 0;
    for (int r = 0; r < rows; ++r) {
      if (!(r & 31))
        usb_poll();
      int sum = 0;
      for (int col = 0; col < cols; col += 32, ++group) {
        int dot;
        if (m->mask)
          dot = wm_sparse(wm_word(m->mask + 4 * group), p, &bit, 4, a.x + col);
        else {
          dot = wm_dense32(p, &a, col);
          p += 16;
        }
        sum += dot * m->step[group];
      }
      dst[r] = sum * scale * m->scale[r];
    }
    return;
  }

  // FMatrix-style patching in the integer domain. Retain one representative
  // dot per group, not its weights. The row and block scales apply AFTER
  // adding the signed correction, with the child's own step. Even at F=4352
  // the valid output sum is bounded by 4352 * 126 * 127 < 2^31.
  int parent[F / 32];
  for (int b = 0; b < (int)m->parents; ++b) {
    if (!(b & 15))
      usb_poll();
    if (m->rowwise) {
      // Reuse the entire integer result. A changed group replaces the
      // parent's contribution, even if only the scale changed.
      const WMByte *step = p;
      p += cols / 32;
      int root = 0;
      for (int g = 0; g < cols / 32; ++g) {
        int dot = wm_dense32(p, &a, g * 32);
        p += 16;
        parent[g] = dot;
        root += dot * step[g];
      }
      dst[b] = root * scale * m->scale[b];
      for (int r = b + m->parents; r < rows; r += m->parents) {
        int sum = root;
        unsigned changes = *p++;
        for (unsigned j = 0; j < changes; ++j) {
          int g = *p++, h = *p++;
          int dot = wm_block(&p, h >> 5, &a, g * 32, parent);
          sum += dot * (h & 31) - parent[g] * step[g];
        }
        dst[r] = sum * scale * m->scale[r];
      }
      continue;
    }
    for (int r = b; r < rows; r += m->parents) {
      int sum = 0;
      for (int col = 0; col < cols; col += 32) {
        unsigned h = *p++, mode = h >> 5;
        int dot = wm_block(&p, mode, &a, col, parent);
        if (r == b)
          parent[col / 32] = dot;
        sum += dot * (int)(h & 31);
      }
      dst[r] = sum * scale * m->scale[r];
    }
  }
}

static float wm_embedding(const WM4Matrix *m, int t, int i) {
  int j = t * D + i;
  int q = wm_code(m->values[j / 2] >> (4 * (j & 1)));
  return q * m->step[j / 32] * m->scale[t];
}
#define project(r, c, dst, w, src) project4(r, c, dst, &(w), src)
#define EMBEDDING(t, i) wm_embedding(&w->embed, t, i)
