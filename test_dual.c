// Test both output rows, extreme signed products and unrolled loop boundaries.
#define generate boot_demo
#include "infer.c"
#undef generate

static unsigned state = 42;
static int random_byte(void) {
  state = state * 1664525u + 1013904223u;
  return (int)(state >> 24) - 128;
}
static int check(int n, int pattern) {
  static _Alignas(4) signed char rows[2 * F], input[F];
  int sums[2] = {0, 0};
  for (int i = 0; i < n; i++) {
    input[i] = pattern ? random_byte() : -128;
    for (int r = 0; r < 2; r++) {
      rows[r * n + i] = pattern ? random_byte() : (r ? 127 : -128);
      sums[r] += input[i] * rows[r * n + i];
    }
  }
  float dst[2], scales[] = {1, 1};
  packed_rows(2, n, dst, (const signed char (*)[n])rows, scales, input, 1);
  return dst[0] == sums[0] && dst[1] == sums[1];
}

void generate(void) {
  init();
  cache_on();
  for (int i = 0; i < 100; i++)
    if (!check(D, i) || !check(F, i))
      return;
  print("pi-llm / ja-wm\ndual: 400 scalar matches including signed "
        "extremes\n[done]\n");
}
