// Bare-metal 4,484-parameter WhiteMatter, three relations, FP32.
#include "build/kinpi/model.h"
#ifndef HOST_KIN
#include "uart.h"
#include "usb.h"
extern void cache_on(void);
#else
#include <stdio.h>
static void usb_poll(void) {}
#endif
// Range reduction to [-ln(2)/2, ln(2)/2] followed by a Taylor polynomial.
static float exponential(float z) {
  if (z < -80)
    return 0;
  if (z > 80)
    z = 80;
  int n = (int)(z * 1.44269504f + (z < 0 ? -0.5f : 0.5f));
  union {
    unsigned bits;
    float f;
  } scale = {(unsigned)(127 + n) << 23};
  float r = z - n * 0.69314718f;
  return scale.f *
         (1 + r * (1 + r * (0.5f + r * (0.16666667f +
                                        r * (0.04166667f + r * 0.00833333f)))));
}

static float dot(const float *u, const float *v, int n) {
  float s = 0;
  for (int i = 0; i < n; i++)
    s += u[i] * v[i];
  return s;
}

static void rms(float *x, const float *w, int n) {
  float s = 1.0f / __builtin_sqrtf(dot(x, x, n) / n + 1e-5f);
  for (int i = 0; i < n; i++)
    x[i] = x[i] * s * w[i];
}
static void mv(float *y, const float *w, const float *x, int n) {
  for (int i = 0; i < n; i++)
    y[i] = dot(w + 8 * i, x, 8);
}
static void rope(float *x, int p) {
  for (int i = 0; i < 2; i++) {
    float a = x[2 * i], b = x[2 * i + 1];
    x[2 * i] = a * rcos[p][i] - b * rsin[p][i];
    x[2 * i + 1] = a * rsin[p][i] + b * rcos[p][i];
  }
}
static void softmax(float *x, int n) {
  float m = x[0], s = 0;
  for (int i = 1; i < n; i++)
    if (x[i] > m)
      m = x[i];
  for (int i = 0; i < n; i++)
    s += x[i] = exponential(x[i] - m);
  for (int i = 0; i < n; i++)
    x[i] /= s;
}
static float kv[2][2][6][4], states[5][8];
static void pool(int pos) {
  for (int r = 0; r < 2; r++) {
    float z[5][8];
    for (int l = 0; l < 5; l++) {
      for (int i = 0; i < 8; i++)
        z[l][i] = states[l][i];
      rms(z[l], pre[r], 8);
    }
    for (int c = 0; c < 2; c++) {
      float mixed[8];
      for (int l = 0; l < 5; l++) {
        int idx = 5 * c + l;
        float a = bias[r][idx];
        for (int j = 0; j < 3; j++)
          a += dot(router[r] + idx * 24 + j * 8, z[2 * j], 8);
        for (int i = 0; i < 8; i++)
          mixed[i] = (l ? mixed[i] : 0) + a * z[l][i];
      }
      rms(mixed, post[r], 8);
      float *dst = kv[r][c][pos + 1];
      mv(dst, project[r][c], mixed, 4);
      if (!r) {
        rms(dst, kn[c], 4);
        rope(dst, pos);
      }
    }
  }
}
// The first five tokens are identical for all 12 possible incoming states.
static void forward(int id, int pos, float *scores) {
  float x[8], y[8], q[8], ctx[8], a[24], att[6];
  for (int i = 0; i < 8; i++)
    x[i] = embedding[id][i];
  for (int l = 0; l < 5; l++) {
    for (int i = 0; i < 8; i++)
      states[l][i] = y[i] = x[i];
    rms(y, layer_att[l], 8);
    mv(q, layer_q[l], y, 8);
    for (int h = 0; h < 8; h += 4) {
      rope(q + h, pos);
      for (int j = 0; j <= pos; j++)
        att[j] = .5f * dot(q + h, kv[0][l & 1][j], 4);
      softmax(att, pos + 1);
      for (int i = 0; i < 4; i++) {
        float v = 0;
        for (int j = 0; j <= pos; j++)
          v += att[j] * kv[1][l & 1][j][i];
        ctx[h + i] = v;
      }
    }
    for (int i = 0; i < 8; i++)
      y[i] = x[i] += dot(layer_out[l] + 8 * i, ctx, 8);
    rms(y, layer_ff[l], 8);
    mv(a, layer_gate[l], y, 24);
    for (int i = 0; i < 24; i++)
      a[i] = a[i] / (1 + exponential(-a[i])) * dot(layer_up[l] + 8 * i, y, 8);
    for (int i = 0; i < 8; i++)
      x[i] += dot(layer_down[l] + 24 * i, a, 24);
  }
  if (pos < 5) {
    pool(pos);
    return;
  }
  rms(x, final_norm, 8);
  float scale = exponential(embedding[23][1]);
  for (int i = 0; i < 12; i++)
    scores[i] = scale * dot(embedding[i], x, 8);
  softmax(scores, 12);
}
enum { LIMIT = 41 };
typedef float Matrix[12][12];
static Matrix cache[3][3][12][12], scratch[LIMIT], relations[3], temp;
static unsigned char ready[3][3][12][12];
static float order;
static void setup_model(void) {
  order = 1 / (1 + exponential(-4 * embedding[23][0]));
  for (int r = 0; r < 2; r++)
    for (int c = 0; c < 2; c++)
      for (int i = 0; i < 4; i++)
        kv[r][c][0][i] = boundary[r][c][i];
}
static void fact(int a, int b, int t, int u, Matrix dst) {
  Matrix *m = &cache[t][u][a][b];
  if (!ready[t][u][a][b]) {
    forward(a, 0, 0);
    forward(b, 1, 0);
    forward(12 + t, 2, 0);
    forward(12 + u, 3, 0);
    forward(18, 4, 0);
    for (int i = 0; i < 12; i++)
      forward(i, 5, (*m)[i]);
    ready[t][u][a][b] = 1;
  }
  for (int i = 0; i < 12; i++)
    for (int j = 0; j < 12; j++)
      dst[i][j] = (*m)[i][j];
}
// The 24x24 fact operator has diagonal active block and absorbing lower block.
// Store only the diagonal and the off-diagonal 12x12 terminal probabilities.
static void fold(int n, int facts) {
  while (n > 1) {
    for (int r = 0; r < n; r += 2) {
      float (*a)[12] = scratch[r], (*b)[12] = scratch[r + 1 < n ? r + 1 : r];
      for (int i = 0; i < 12; i++)
        for (int j = 0; j < 12; j++) {
          if (r + 1 == n) {
            temp[i][j] = a[i][j];
            continue;
          }
          float ba = 0, ab = 0;
          if (facts) {
            ba = b[i][i] * a[i][j] + (i == j ? 0 : b[i][j]);
            ab = a[i][i] * b[i][j] + (i == j ? 0 : a[i][j]);
          } else
            for (int k = 0; k < 12; k++) {
              ba += b[i][k] * a[k][j];
              ab += a[i][k] * b[k][j];
            }
          temp[i][j] = order * ba + (1 - order) * ab;
        }
      for (int i = 0; i < 12; i++)
        for (int j = 0; j < 12; j++)
          scratch[r / 2][i][j] = temp[i][j];
    }
    n = (n + 1) / 2;
  }
}
// [a,b,relation]...,18,[outer,...,inner],start. Excludes wire offset.
static int infer(const int *p, int n) {
  int nf = 0, k = 0;
  while (k < n && p[k] != 18) {
    if (nf == LIMIT || k + 2 >= n || (unsigned)p[k] >= 12 ||
        (unsigned)p[k + 1] >= 12 || p[k] == p[k + 1] ||
        (unsigned)(p[k + 2] - 12) >= 3)
      return -1;
    k += 3;
    nf++;
  }
  int hops = n - k - 2;
  if (!nf || hops < 1 || hops > LIMIT || (unsigned)p[n - 1] >= 12)
    return -1;
  int used = 0;
  for (int j = 0; j < hops; j++) {
    int u = p[k + 1 + j] - 12;
    if ((unsigned)u >= 3)
      return -1;
    if (!(used & (1 << u))) {
      for (int i = 0; i < nf; i++) {
        fact(p[3 * i], p[3 * i + 1], p[3 * i + 2] - 12, u, scratch[i]);
        usb_poll();
      }
      fold(nf, 1);
      for (int i = 0; i < 12; i++)
        for (int h = 0; h < 12; h++)
          relations[u][i][h] = scratch[0][i][h];
      used |= 1 << u;
    }
  }
  for (int j = 0; j < hops; j++)
    for (int i = 0; i < 12; i++)
      for (int h = 0; h < 12; h++)
        scratch[j][i][h] = relations[p[k + 1 + j] - 12][i][h];
  fold(hops, 0);
  float *row = scratch[0][p[n - 1]];
  int best = 0;
  for (int i = 1; i < 12; i++)
    if (row[i] > row[best])
      best = i;
  return best;
}
#ifdef HOST_KIN
int main(void) {
  setup_model();
  int n, p[127];
  while (scanf("%d", &n) == 1) {
    if (n < 1 || n > 127)
      return 1;
    for (int i = 0; i < n; i++)
      if (scanf("%d", &p[i]) != 1)
        return 1;
    printf("%d\n", infer(p, n));
  }
}
#else
static void print(const char *s) {
  while (*s) {
    if (*s == '\n') {
      send('\r');
      transcript[produced++] = '\r';
    }
    send(*s);
    transcript[produced++] = *s++;
  }
}
static const int demo[] = {7, 0, 12, 7, 3,  12, 3,  4,  14, 4,  10, 13,
                           0, 5, 14, 5, 11, 13, 18, 13, 14, 12, 7};
static void answer(int use_custom) {
  int input[127], len = (int)custom_len - 1;
  for (int i = 0; i < len; i++)
    input[i] = custom[i + 1] - 3;
  streaming = 0;
  int y =
      use_custom ? infer(input, len) : infer(demo, sizeof demo / sizeof *demo);
  produced = sent = 0;
  print("pi-llm / ja-wm4k kin-v1\n");
  if (y < 0)
    print("invalid input");
  else
    print(labels[y]);
  print("\n[done]\n");
  streaming = 1;
}
void generate(void) {
  init();
  UART(0x30) = 0x301;
  usb_init();
  unsigned start = NOW;
  while (online && !configured && NOW - start < 5000000u)
    usb_poll();
  cache_on();
  setup_model();
  answer(0);
  for (;;) {
    usb_poll();
    // QEMU serial fallback when USB controller is unavailable.
    if (!online && !(UART(0x18) & 0x10))
      receive_byte((byte)UART(0));
    if (command == 'c' || command == 'r') {
      int use_custom = command == 'c';
      command = 0;
      answer(use_custom);
    } else if (command == 'p') {
      command = 0;
      sent = 0;
      streaming = 1;
    }
  }
}
#endif
