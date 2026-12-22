// Native adapter for the Go compression experiment. Keep the ARM forward
// pass, activation quantization, sampling and KV updates in one place.
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#define WM4_HOST
static void observe(int layer, int down, const float *input);
#include "../../infer.c"
#ifdef WM4
#include "check_wm4.h"
#endif

static int calibrate, capture;
static double energy[L][D + F];

static void observe(int l, int down, const float *input) {
  if (capture && l == 0) {
    signed char a[F];
    int n = down ? F : D;
    activate8(n, a, input);
    if (fwrite(a, 1, n, stdout) != (size_t)n)
      exit(1);
  }
  if (!calibrate)
    return;
  double *row = energy[l] + (down ? D : 0);
  for (int i = 0; i < (down ? F : D); ++i)
    row[i] += (double)input[i] * input[i];
}

static int load(FILE *f) {
#ifdef WM4
  if (fseek(f, 0, SEEK_END))
    return 0;
  long n = ftell(f);
  if (n <= 0 || n > WM_BYTES || fseek(f, 0, SEEK_SET))
    return 0;
  unsigned char *p = malloc(n);
  return p && fread(p, 1, n, f) == (size_t)n && wm4_bind(&weights, p, p + n);
#else
  return fread(&weights, 1, sizeof weights, f) == sizeof weights &&
         fgetc(f) == EOF && !ferror(f);
#endif
}

static int score(const uint16_t *ids) {
  double loss = 0;
  int hits = 0;
  for (int p = 0; p < 63; p++) {
    forward(ids[p], p);
    if (calibrate)
      continue;
    norm(weights.final);
    project(V, D, logits, weights.embed, y);
    int best = 0;
    for (int j = 1; j < V; j++)
      if (logits[j] > logits[best])
        best = j;
    double z = 0;
    for (int j = 0; j < V; j++)
      z += exp((double)logits[j] - logits[best]);
    loss += log(z) + logits[best] - logits[ids[p + 1]];
    hits += best == ids[p + 1];
    printf("%04x", best);
  }
  if (!calibrate)
    printf(" %d %.12f\n", hits, loss);
  return isfinite(loss);
}

// Each row is a BOS followed by 63 targets or a zero-padded prompt.
static void generate_sample(const uint16_t *ids, int n) {
  seed = 42;
  generated = 0;
  for (int p = 0; p < n; p++)
    forward(ids[p], p);
  while (generated < 32) {
    int id = sample();
    if (id == 2)
      break;
    printf("%s", piece[id]);
    if (++generated >= MIN_GENERATION && id == PERIOD_ID)
      break;
    if (generated < 32)
      forward(id, n++);
  }
  printf("\n");
}

static double now(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return ts.tv_sec + ts.tv_nsec * 1e-9;
}

static int bench(const uint16_t *ids) {
  for (int i = 0; i < 4; i++)
    forward(ids[i], i);
  double start = now();
  double check = 0;
  for (int i = 4; i < 20; i++) {
    forward(ids[i], i);
    norm(weights.final);
    project(V, D, logits, weights.embed, y);
    for (int j = 0; j < V; ++j)
      check += logits[j] * (j + 1);
  }
  printf("%.9f %.12g\n", now() - start, check);
  return isfinite(check);
}

int main(int argc, char **argv) {
  if (argc != 3)
    return 1;
  FILE *f = fopen(argv[2], "rb");
  if (!f || !load(f) || fclose(f)) {
    fprintf(stderr, "invalid model %s\n", argv[2]);
    return 1;
  }
#ifdef WM4
  if (!strcmp(argv[1], "dump"))
    return dump_model();
#endif
  capture = !strcmp(argv[1], "inputs");
  calibrate = !strcmp(argv[1], "calibrate");
  int sample_mode = !strcmp(argv[1], "sample");
  int timing = !strcmp(argv[1], "bench");
  if (!capture && !calibrate && !sample_mode && !timing &&
      strcmp(argv[1], "score"))
    return 1;
  uint16_t ids[64];
  int rows = 0;
  size_t bytes;
  while ((bytes = fread(ids, 1, sizeof ids, stdin))) {
    if (bytes != sizeof ids || ids[0] != 1)
      return 1;
    int n = 1;
    for (; n < 64 && ids[n]; n++)
      if (ids[n] < 3 || ids[n] >= V)
        return 1;
    if (!sample_mode && n != 64)
      return 1;
    for (int i = n; i < 64; i++)
      if (ids[i])
        return 1;
    if (capture)
      forward(ids[0], 0);
    else if (sample_mode)
      generate_sample(ids, n);
    else if (!(timing ? bench(ids) : score(ids)))
      return 1;
    fflush(stdout);
    ++rows;
  }
  if (calibrate && fwrite(energy, 1, sizeof energy, stdout) != sizeof energy)
    return 1;
  return !rows || ferror(stdin) || ferror(stdout);
}
