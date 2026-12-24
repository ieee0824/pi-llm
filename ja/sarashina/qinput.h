// Direct P4 prefill only. The caller has checked n in 1..16, k in
// 32..QCols and stride >= k. Input and output each have room for 16 rows.
#ifndef SARA_QUAD_MIN
#define SARA_QUAD_MIN 17
#endif

static inline u32 q_use_quad(u32 n) {
  return n > 1 && (n >= SARA_QUAD_MIN || ((n + 1) & 2) == 0);
}

static inline void q_interleave4(float *out, const float *x,
                                 u32 n, u32 k, u32 stride) {
  for (u32 a=0; a<n; a+=4) {
    const float *x0 = x+a*stride;
    const float *x1 = a+1<n ? x0+stride : x0;
    const float *x2 = a+2<n ? x1+stride : x1;
    const float *x3 = a+3<n ? x2+stride : x2;
    for (u32 i=0; i<k; i++) {
      out[a*k+4*i] = x0[i];
      out[a*k+4*i+1] = x1[i];
      out[a*k+4*i+2] = x2[i];
      out[a*k+4*i+3] = x3[i];
    }
  }
}

// One outstanding QPU job at most. The Rust caller may reuse the previous
// layout only within a single read-only input group and column range.
// Odd tails repeat the final valid vector; no padded row escapes to callers.
static inline void q_prepare_input(float *out, const float *x, u32 n, u32 k,
                                   u32 stride, int paired, int quad, int reuse) {
  if (reuse) return;
  if (quad) {
    q_interleave4(out, x, n, k, stride);
  } else if (paired) {
    for (u32 a=0; a<n; a+=2) {
      const float *left = x+a*stride;
      const float *right = a+1<n ? left+stride : left;
      for (u32 i=0; i<k; i++) {
        out[a*k+2*i] = left[i];
        out[a*k+2*i+1] = right[i];
      }
    }
  } else {
    for (u32 a=0; a<n; a++) {
      for (u32 i=0; i<k; i++) out[a*k+i] = x[a*stride+i];
    }
  }
}
