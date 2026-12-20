#ifdef MERGED
#include "build/merged/tables.h"
#elif defined(HUNDRED)
#include "build/hundred/tables.h"
#elif defined(TEN)
#include "build/ten/tables.h"
#elif defined(WHITEMATTER)
#include "build/wm/tables.h"
#elif defined(JAPANESE)
#include "build/ja/tables.h"
#else
#include "build/tables.h"
#endif
#ifdef HOST_SCORE
#define VOCAB_END WM_END
static void usb_poll(void) {}
#else
#include "uart.h"
#include "usb.h"
#endif

#ifdef JAPANESE
#include "ja/int8.h"
#else
#define EMBEDDING(t, i) w->embed[t][i]
#define ATT_SCALE 0.35355339f
enum { D = 64, F = 172, L = 5, K = 32, V = 512, T = 512, H = 8 };
typedef struct {
  float embed[V][D], att[L][D];
  float q[L][D][D], k[L][K][D], v[L][K][D], out[L][D][D];
  float ff[L][D], gate[L][F][D], down[L][D][F], up[L][F][D], final[D];
} Model;
#endif
extern const Model weights;
#ifdef WHITEMATTER
static float keys[CHANNELS][T][K], values[CHANNELS][T][K];
#else
static float keys[L][T][K], values[L][T][K];
#endif
static float x[D], y[D], q[D], ctx[D], a[F], b[F], prob[T], logits[V];

#ifndef HOST_SCORE
static void print(const char *s) {
  while (*s) {
    if (produced < sizeof transcript - 1) {
      if (*s == '\n')
        transcript[produced++] = '\r';
      transcript[produced++] = *s;
    }
    if (*s == '\n')
      send('\r');
    if (*s == '\n' || (unsigned char)*s >= ' ')
      send(*s);
    s++;
  }
}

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

static void norm(const float *w) {
  float s = 1 / __builtin_sqrtf(dot(x, x, D) / D + 1e-5f);
  for (int i = 0; i < D; i++)
    y[i] = x[i] * s * w[i];
}

#ifndef JAPANESE
static void project(int rows, int cols, float *dst, const float w[][cols],
                    const float *src) {
  for (int i = 0; i < rows; i++)
    dst[i] = dot(w[i], src, cols);
}

#endif
static void rotate(float *u, int n, int pos) {
  for (int i = 0; i < n; i += 2) {
    float c = rope[pos][i % H], s = rope[pos][i % H + 1], t = u[i];
    u[i] = c * t - s * u[i + 1];
    u[i + 1] = s * t + c * u[i + 1];
  }
}

static float softmax(float *p, int n, float inv_temp) {
  float max = p[0], sum = 0;
  for (int i = 1; i < n; i++)
    if (p[i] > max)
      max = p[i];
  for (int i = 0; i < n; i++)
    sum += (p[i] = exponential((p[i] - max) * inv_temp));
  return sum;
}

static void attention(int l, int pos) {
  for (int h = 0; h < D / H; h++) {
    int offset = (h / 2) * H; // two query heads share each key/value head
    for (int t = 0; t <= pos; t++)
      prob[t] = dot(q + h * H, keys[l][t] + offset, H) * ATT_SCALE;
    float inv = 1 / softmax(prob, pos + 1, 1);
    for (int i = 0; i < H; i++) {
      float sum = 0;
      for (int t = 0; t <= pos; t++)
        sum += prob[t] * values[l][t][offset + i];
      ctx[h * H + i] = sum * inv;
    }
  }
}

#ifdef WHITEMATTER
#include "ja/mix.h"
#endif
static void forward(int token_id, int pos) {
  const Model *w = &weights;
#ifdef WHITEMATTER
  if (pos == 0)
    for (int ch = 0; ch < CHANNELS; ch++)
      for (int d = 0; d < K; d++) {
        keys[ch][0][d] = w->boundary[0][ch][d];
        values[ch][0][d] = w->boundary[1][ch][d];
      }
#endif
  for (int i = 0; i < D; i++)
    x[i] = EMBEDDING(token_id, i);
  for (int l = 0; l < L; l++) {
    usb_poll();
    norm(w->att[l]);
    project(D, D, q, w->q[l], y);
#ifdef WHITEMATTER
    for (int d = 0; d < D; d++)
      sources[l][d] = x[d];
    rotate(q, D, pos);
    attention(l % CHANNELS, pos);
#else
    project(K, D, keys[l][pos], w->k[l], y);
    project(K, D, values[l][pos], w->v[l], y);
    rotate(q, D, pos);
    rotate(keys[l][pos], K, pos);
    attention(l, pos);
#endif
    project(D, D, y, w->out[l], ctx);
    for (int i = 0; i < D; i++)
      x[i] += y[i];
    norm(w->ff[l]);
    project(F, D, a, w->gate[l], y);
    project(F, D, b, w->up[l], y);
    for (int i = 0; i < F; i++)
      a[i] *= b[i] / (1 + exponential(-a[i]));
    project(D, F, y, w->down[l], a);
    for (int i = 0; i < D; i++)
      x[i] += y[i];
  }
#ifdef WHITEMATTER
  update_pool(pos);
#endif
}

#ifndef HOST_SCORE
static unsigned seed = 42;
#ifdef HUNDRED
static unsigned generated;
#ifdef FIXED_BENCH
#define MIN_GENERATION 16
#else
#define MIN_GENERATION 12
#endif
#endif
static int sample(void) {
  seed ^= seed << 13;
  seed ^= seed >> 17;
  seed ^= seed << 5;
  norm(weights.final);
  project(V, D, logits, weights.embed, y);
#ifdef WHITEMATTER
  logits[0] = logits[1] = -1e9f;
#ifdef HUNDRED
  logits[3] = -1e9f; // unrepresentable character
  if (generated < MIN_GENERATION)
    logits[2] = -1e9f; // a full stop at the end of a prompt can trigger EOS
  // Limit rare continuations without reordering the sampling distribution.
  float best[32];
  for (int j = 0; j < 32; ++j)
    best[j] = -1e9f;
  for (int i = 2; i < V; ++i) {
    if (logits[i] <= best[31])
      continue;
    int j = 31;
    while (j && logits[i] > best[j - 1]) {
      best[j] = best[j - 1];
      --j;
    }
    best[j] = logits[i];
  }
  for (int i = 2; i < V; ++i)
    if (logits[i] < best[31])
      logits[i] = -1e9f;
#endif
  for (int i = VOCAB_END; i < V; i++)
    logits[i] = -1e9f;
#endif
  float r = (seed >> 8) * (1.0f / 16777216) * softmax(logits, V, 1.0f / 0.75f);
  for (int i = 0; i < V; i++)
    if ((r -= logits[i]) < 0)
      return i;
  return 2;
}

#ifdef TEN
extern void cache_on(void);
static void decimal(unsigned value) {
  char digits[11];
  int n = 10;
  digits[n] = 0;
  do {
    digits[--n] = '0' + value % 10;
    value /= 10;
  } while (value);
  print(digits + n);
}
#elif defined(ARM_FAST)
#include "bench.h"
#endif
static void story(const int *prefix, int length) {
  sent = produced = 0;
#ifdef TEN
#ifdef HUNDRED
  unsigned elapsed = 0;
  generated = 0;
#ifdef MERGED
  print("pi-llm / ja-wm45\n");
#else
  print("pi-llm / ja-wm100\n");
#endif
#else
  unsigned generated = 0, elapsed = 0;
  print("pi-llm / ja-wm10\n");
#endif
#elif defined(WHITEMATTER)
  print("pi-llm / ja-wm\n");
#elif defined(JAPANESE)
  print("pi-llm / ja-1M\n");
#else
  print("pi-llm / stories260K\n");
#endif
  int token_id = 1;
  for (int pos = 0; pos < T; pos++) {
    usb_poll();
    if (command == 'r' || command == 'c' || command == 'B')
      return;
    if (command == 'p') {
      streaming = 1;
      sent = 0;
      command = 0;
    }
#ifdef TEN
    unsigned start = NOW;
#endif
    forward(token_id, pos);
    token_id = pos + 1 < length ? prefix[pos + 1] : sample();
    if (token_id <= 2)
      break;
#ifdef TEN
    if (pos + 1 >= length) {
      elapsed += NOW - start;
      generated++;
    }
#endif
    const char *s = piece[token_id];
    print(s + (pos == 0 && *s == ' '));
#ifdef HUNDRED
    // A short USB demo, finishing at a sentence boundary when possible.
#ifdef FIXED_BENCH
    if (generated >= MIN_GENERATION)
#else
    if (generated >= 32 || (generated >= MIN_GENERATION && token_id == PERIOD_ID))
#endif
      break;
#endif
  }
#ifdef TEN
  print("\n[stats tokens=");
  decimal(generated);
  print(" us=");
  decimal(elapsed);
  print("]");
#endif
  print("\n[done]\n");
}

void generate(void) {
  init();
  usb_init();
#ifdef TEN
  // Service EP0 continuously during enumeration before the first long matmul.
  // Keep standalone UART boot working when no host is present.
  unsigned usb_start = NOW;
  while (online && !configured && NOW - usb_start < 5000000u)
    usb_poll();
#endif
#ifdef ARM_FAST
  // The mailbox power handshake must finish before enabling D-cache.
  cache_on();
#ifdef BENCH_TEST
  benchmark();
  for (;;) {
  }
#endif
#endif
  story(prompt, sizeof prompt / sizeof *prompt);
  for (;;) {
    usb_poll();
#if defined(ARM_FAST) && !defined(TEN)
    if (command == 'B') {
      command = 0;
      benchmark();
    }
#endif
    if (command == 'r' || command == 'c') {
      int use_custom = command == 'c';
      command = 0;
      streaming = 1;
      if (use_custom)
        story(custom, custom_len);
      else
        story(prompt, sizeof prompt / sizeof *prompt);
    }
    if (command == 'p') {
      command = 0;
      streaming = 1;
      sent = 0;
    }
  }
}
#endif
