// Quantized rows followed by their FP32 scales. See internal/prepare/model.go.
#ifdef MERGED
enum { D=1152, F=1152, L=5, K=576, T=112, H=32, V=8192, CHANNELS=2 };
#define ATT_SCALE 0.1767766952966369f
#elif defined(HUNDRED)
enum { D=1152, F=4352, L=5, K=576, T=112, H=32, V=8192, CHANNELS=2 };
#define ATT_SCALE 0.1767766952966369f
#elif defined(TEN)
enum {
  D = 384,
  F = 1152,
  L = 5,
  K = 192,
  T = 112,
  H = 32,
  V = 4096,
  CHANNELS = 2
};
#define ATT_SCALE 0.1767766952966369f
#else
#define ATT_SCALE 0.25f
enum { D = 128, F = 384, L = 5, K = 64, T = 112, H = 16 };
#ifdef WHITEMATTER
enum { V = 576, CHANNELS = 2 };
#else
enum { V = 256 };
#endif
#endif
#define MATRIX(rows, cols)                                                     \
  struct {                                                                     \
    signed char data[rows][cols];                                              \
    float scale[rows];                                                         \
  }
#ifdef WHITEMATTER
typedef struct {
  float pre[D], router[CHANNELS][L][3][D], bias[CHANNELS][L], post[D];
  MATRIX(K, D) proj[CHANNELS];
} Mixer;
#endif
typedef struct {
  MATRIX(V, D) embed;
  float att[L][D];
  MATRIX(D, D) q[L];
#ifndef WHITEMATTER
  MATRIX(K, D) k[L], v[L];
#endif
  MATRIX(D, D) out[L];
  float ff[L][D];
  MATRIX(F, D) gate[L];
  MATRIX(D, F) down[L];
  MATRIX(F, D) up[L];
  float final[D];
#ifdef WHITEMATTER
  Mixer mix[2];
  float kn[CHANNELS][H], boundary[2][CHANNELS][K];
#endif
} Model;
#ifdef WHITEMATTER
_Static_assert(sizeof(Model) == WM_BYTES, "WhiteMatter model layout mismatch");
#else
_Static_assert(sizeof(Model) == 1048064, "model layout mismatch");

#endif
#ifdef ARM_FAST
#include "dual.h"
#endif
static void project8(int rows, int cols, float *dst,
                     const signed char w[][cols], const float *scales,
                     const float *src) {
  // Quantize activations once per matrix. 4352 * 127^2 fits int32.
  _Alignas(4) signed char input[F];
  float peak = 1e-9f;
  for (int i = 0; i < cols; i++) {
    float v = __builtin_fabsf(src[i]);
    if (v > peak)
      peak = v;
  }
  float inv = 127 / peak;
  for (int i = 0; i < cols; i++)
    input[i] = (int)(src[i] * inv + (src[i] < 0 ? -.5f : .5f));
#ifdef ARM_FAST
  if (use_dual) {
    packed_rows(rows, cols, dst, w, scales, input, peak / 127);
    return;
  }
#endif
  for (int r = 0; r < rows; r++) {
    int acc = 0;
    for (int i = 0; i < cols; i++)
      acc += w[r][i] * input[i];
    dst[r] = acc * (peak / 127) * scales[r];
  }
}
#define project(r, c, dst, w, src) project8(r, c, dst, (w).data, (w).scale, src)
#define EMBEDDING(t, i) (w->embed.data[t][i] * w->embed.scale[t])
