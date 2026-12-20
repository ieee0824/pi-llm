// All current matrices have word-aligned rows and multiples of 16 columns.
// Sign-extend lanes 0/2 and 1/3. Pack the activation vector once per matrix.
static int use_dual = 1;
static inline unsigned lanes(unsigned word) {
  unsigned v;
  __asm__("sxtb16 %0,%1" : "=r"(v) : "r"(word));
  return v;
}
static inline unsigned odd_lanes(unsigned word) {
  unsigned v;
  __asm__("sxtb16 %0,%1,ror #8" : "=r"(v) : "r"(word));
  return v;
}
extern unsigned long long dual_dot(const signed char *, const unsigned *, int);
_Static_assert(D % 16 == 0 && F % 16 == 0 && K % 2 == 0 && V % 2 == 0,
               "dual dot dimensions");
static inline unsigned word_at(const signed char *p) {
  unsigned v;
  __builtin_memcpy(&v, __builtin_assume_aligned(p, 4), 4);
  return v;
}
static void packed_rows(int rows, int cols, float *dst,
                        const signed char w[][cols], const float *scales,
                        const signed char *input, float step) {
  unsigned packed[F / 2];
  for (int i = 0; i < cols; i += 4) {
    unsigned v = word_at(input + i);
    packed[i / 2] = lanes(v);
    packed[i / 2 + 1] = odd_lanes(v);
  }
  for (int r = 0; r < rows; r += 2) {
#ifdef TEN
    if ((r & 63) == 0)
      usb_poll();
#endif
    unsigned long long pair = dual_dot(w[r], packed, cols);
    dst[r] = (int)pair * step * scales[r];
    dst[r + 1] = (int)(pair >> 32) * step * scales[r + 1];
  }
}
