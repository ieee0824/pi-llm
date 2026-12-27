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

#if (QWEN_SETUP & 1)
// Both sources are 32-bit aligned. LDM places each group of four in
// alternating registers, so the STM writes complete [left,right] pairs.
extern void qw_interleave2(float *dst, const float *a, const float *b, u32 k);
__asm__(
    ".pushsection .text.qw_interleave2,\"ax\",%progbits\n"
    ".arm\n.balign 32\n"
    ".global qw_interleave2\n.type qw_interleave2,%function\n"
    "qw_interleave2:\n"
    "push {r4-r11}\n"
    "1:\n"
#if defined(QWEN_LINES)
    // Hint both 32-byte lines consumed by the next iteration. The
    // second address must still be inside each source slice.
    "cmp r3,#24\n"
    "bls 2f\n"
    "pld [r1,#64]\n"
    "pld [r2,#64]\n"
    "pld [r1,#96]\n"
    "pld [r2,#96]\n"
    "2:\n"
#elif defined(QWEN_PREFETCH_PAIR)
    // 16 pairs per iteration. Never hint past either source slice.
    "cmp r3,#32\n"
    "bls 2f\n"
    "pld [r1,#128]\n"
    "pld [r2,#128]\n"
    "2:\n"
#endif
    ".rept 4\n"
    "ldmia r1!,{r4,r6,r8,r10}\n"
    "ldmia r2!,{r5,r7,r9,r11}\n"
    "stmia r0!,{r4-r11}\n"
    ".endr\n"
    "subs r3,r3,#16\n"
    "bne 1b\n"
    "pop {r4-r11}\n"
    "bx lr\n"
    ".size qw_interleave2,.-qw_interleave2\n.popsection\n");
#endif

#ifdef QWEN_DEPTH3
// Single outstanding call, enabled only for three proposed decode rows.
// An ordinary three-row prompt chunk retains the old four-way prefill.
static u32 q_verify_three;
void hal_q_depth3(u32 enabled) { q_verify_three=enabled; }
u32 hal_q_depth3_active(void) { return q_verify_three; }
#endif

// One outstanding QPU job at most. The Rust caller may reuse the previous
// layout only within a single read-only input group and column range.
// Odd tails repeat the final valid vector; no padded row escapes to callers.
static inline void q_prepare_input(float *out, const float *x, u32 n, u32 k,
                                   u32 stride, int paired, int quad, int reuse) {
  if (reuse) return;
#ifdef QWEN_DEPTH3
  if(q_verify_three && n==3 && paired && !quad) {
    for(u32 i=0;i<k;i++){
      out[3*i]=x[i];
      out[3*i+1]=x[stride+i];
      out[3*i+2]=x[2*stride+i];
    }
    return;
  }
#endif
#if (QWEN_SETUP & 1)
  if (paired && !quad && n==2 && k && !(k%16)) {
    qw_interleave2(out,x,x+stride,k);
    return;
  }
#endif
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
