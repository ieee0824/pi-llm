#ifdef PIXEL_A
#include "build/pixel-a/tables.h"
#elif defined(MERGED)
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
#if PIXEL_W2
#define EMBEDDING(t, i) pass_input[i]
#else
#define EMBEDDING(t, i) w->embed[t][i]
#endif
#define ATT_SCALE 0.35355339f
#ifdef PIXEL_A
enum { D = 96, F = 320, L = 5, K = 48, V = 4352, H = 8, CHANNELS = 2 };
#if PIXEL_W2
enum { T = MAX_PROMPT + PIXEL_MAX_OUTPUT, PASSES = 2 };
#else
enum { T = (PIXEL_LOCAL && PIXEL_WINDOW > 256) ? 512 : 256, PASSES = 1 };
enum { WINDOW = PIXEL_LOCAL ? PIXEL_WINDOW : T,
       OVERLAP = PIXEL_LOCAL ? PIXEL_OVERLAP : 32 };
_Static_assert(OVERLAP > 0 && OVERLAP < WINDOW && WINDOW <= T &&
               (WINDOW - OVERLAP) % 2 == 0, "invalid replay window");
#endif
_Static_assert(sizeof rope / sizeof rope[0] >= T, "short RoPE table");
typedef struct {
  float pre[D], router[CHANNELS][L][3][D], bias[CHANNELS][L], post[D];
  float proj[CHANNELS][K][D];
} Mixer;
typedef struct {
  float embed[V][D], att[L][D], q[L][D][D], out[L][D][D];
  float ff[L][D], gate[L][F][D], down[L][D][F], up[L][F][D], final[D];
  Mixer mix[2];
  float kn[CHANNELS][H], boundary[2][CHANNELS][K];
#if PIXEL_W2
  float qa[L+1][D], qb[(L+1)*D];
  float va[CHANNELS][6][D], vb[CHANNELS][K*6];
  float recall[7];
#endif
} Model;
_Static_assert(sizeof(Model) == WM_BYTES && V+3 == WM_END, "Pixel A layout");
#else
enum { D = 64, F = 172, L = 5, K = 32, V = 512, T = 512, H = 8 };
typedef struct {
  float embed[V][D], att[L][D];
  float q[L][D][D], k[L][K][D], v[L][K][D], out[L][D][D];
  float ff[L][D], gate[L][F][D], down[L][D][F], up[L][F][D], final[D];
} Model;
#endif
#endif
#if defined(WM4_HOST) || defined(WM4)
static Model weights;
#elif PIXEL_QPU
extern Model weights;
#else
extern const Model weights;
#endif
#ifdef PIXEL_A
static float sweep_k[4*PASSES][CHANNELS][T][K], sweep_v[4*PASSES][CHANNELS][T][K];
static float (*keys)[T][K], (*values)[T][K];
#elif defined(WHITEMATTER)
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

#include "exponential.h"

static float dot(const float *u, const float *v, int n) {
  float s = 0;
  for (int i = 0; i < n; i++)
    s += u[i] * v[i];
  return s;
}

#if PIXEL_QPU
#include "qpu/pixel.h"
#endif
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

#if PIXEL_W2
// A pass uses one immutable input for both active sweeps. Only the second
// pass adds B(Ax) to query and value projections, without a second model.
static float pass_input[D];
static int second_pass;
static void add_delta(float *dst, const float *src, const float left[][D],
                      const float *right, int rows, int rank) {
  float inner[6];
  project(rank, D, inner, left, src);
  for (int i = 0; i < rows; ++i)
    dst[i] += dot(right + i * rank, inner, rank);
}
#endif
#ifdef WHITEMATTER
#include "ja/mix.h"
#endif
static void run_layers(int token_id, int pos) {
  const Model *w = &weights;
#if PIXEL_W2
  (void)token_id;
#endif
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
#if PIXEL_W2
    if (second_pass)
      add_delta(q, y, w->qa + l, w->qb + l*D, D, l == L-1 ? 2 : 1);
#endif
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
#ifdef WM4_HOST
    observe(l, 0, y);
#endif
#if PIXEL_QPU
    if (!(qactive & QGate) || !qrun(QRows+l*QFF,QFF,y,a,b))
#endif
    {
      project(F, D, a, w->gate[l], y);
      project(F, D, b, w->up[l], y);
    }
    for (int i = 0; i < F; i++)
      a[i] *= b[i] / (1 + exponential(-a[i]));
#ifdef WM4_HOST
    observe(l, 1, a);
#endif
    project(D, F, y, w->down[l], a);
    for (int i = 0; i < D; i++)
      x[i] += y[i];
  }
}

#ifdef PIXEL_A
// Match the four alternating cache snapshots of pixelDecoder.push.
// A sweep reads only earlier positions. Its update is first visible in
// the next sweep, including when the current position is skipped.
#if PIXEL_W2
static void pixel_pass(int token_id, int pos, int base) {
#else
static void forward(int token_id, int pos) {
  enum { base = 0 };
#endif
  if (pos == 0)
    for (int t = 0; t < 4; t++)
      for (int c = 0; c < CHANNELS; c++)
        for (int i = 0; i < K; i++) {
          sweep_k[base+t][c][0][i] = weights.boundary[0][c][i];
          sweep_v[base+t][c][0][i] = weights.boundary[1][c][i];
        }
  for (int l = 0; l < L; l++)
    for (int i = 0; i < D; i++)
#if PIXEL_W2
      sources[l][i] = pass_input[i];
#else
      sources[l][i] = weights.embed[token_id][i];
#endif
  keys = sweep_k[base];
  values = sweep_v[base];
  update_pool(pos);
  for (int t = 0; t < 4; t++) {
    keys = sweep_k[base+t];
    values = sweep_v[base+t];
    if ((t & 1) == (pos & 1)) {
      run_layers(token_id, pos);
      if (t < 3) {
        keys = sweep_k[base+t+1];
        values = sweep_v[base+t+1];
        update_pool(pos);
      }
    } else if (t < 3 && pos+1 < T) {
      for (int c = 0; c < CHANNELS; c++)
        for (int i = 0; i < K; i++) {
          sweep_k[base+t+1][c][pos+1][i] = keys[c][pos+1][i];
          sweep_v[base+t+1][c][pos+1][i] = values[c][pos+1][i];
        }
    }
  }
}
#if PIXEL_W2
static void forward(int token_id, int pos) {
  second_pass = 0;
  for (int i = 0; i < D; ++i)
    pass_input[i] = weights.embed[token_id][i];
  pixel_pass(token_id, pos, 0);
  second_pass = 1;
  for (int i = 0; i < D; ++i)
    pass_input[i] = x[i];
  pixel_pass(token_id, pos, 4);
}
#endif
#else
static void forward(int token_id, int pos) {
  run_layers(token_id, pos);
#ifdef WHITEMATTER
  update_pool(pos);
#endif
}
#endif

#if !defined(HOST_SCORE) || defined(WM4_HOST)
#ifdef PIXEL_A
// On the wire and in the piece table, IDs 0..2 are reserved. The model
// itself has no BOS/EOS. Generate whole characters for the USB terminal.
_Static_assert((MAX_PROMPT + PIXEL_MAX_OUTPUT) * 4 + 128 < sizeof transcript,
               "response does not fit USB replay buffer");
#if PIXEL_W2
#include "pixel_recall.h"
#else
#include "pixel_sample.h"
_Static_assert((int)PIXEL_MAX_OUTPUT <= (int)PIXEL_HISTORY, "sampler history too short");
_Static_assert(PIXEL_K >= 0 && PIXEL_K <= 64, "use 0 for all or 1..64");
_Static_assert(PIXEL_TEMP >= 0 && PIXEL_PENALTY >= 1, "invalid sampler");
_Static_assert(PIXEL_MIN_P >= 0 && PIXEL_MIN_P <= 1, "invalid min-p");
static PixelSampler sampler;
#if PIXEL_PROMPT_CACHE
// Experimental exact prefix cache. Wire IDs use a 259 offset for full
// characters. Only the original prompt can supply the next character.
static const int *source;
static int source_length;
static void recall_prompt(void) {
  int total = source_length + (int)sampler.count;
  int best = 0, candidate = 0;
  for (int i = 4; i < source_length; ++i) {
    int n = 0;
    while (n < i && i < total - n - 1) {
      int pos = total - n - 1;
      int id = pos < source_length ? source[pos] :
               259 + sampler.history[pos - source_length];
      if (source[i - n - 1] != id) break;
      ++n;
    }
    if (n > best) {
      best = n;
      candidate = source[i];
    } else if (n == best && source[i] != candidate) {
      candidate = 0;
    }
  }
  if (best >= 4 && candidate >= 259 && candidate < V + 3)
    logits[candidate-3] += 2.77258872f; // 4 bits in natural-log units
}
#endif
#if PIXEL_GUARD
_Static_assert(OPEN_QUOTE_ID >= 259 && CLOSE_QUOTE_ID >= 259 &&
               OPEN_QUOTE_ID < V+3 && CLOSE_QUOTE_ID < V+3, "quote IDs missing");
static int quoted;
static void guard_text(void) {
  logits[(quoted ? OPEN_QUOTE_ID : CLOSE_QUOTE_ID)-3] = -1e20f;
#if PIXEL_GUARD >= 2
  // Do not complete a third immediately adjacent copy of a short phrase.
  const unsigned short *h = sampler.history;
  int n = sampler.count;
  for (int k = 2; k <= 8 && 3*k <= n+1; ++k) {
    int j = n-3*k+1;
    while (j < n-k && h[j] == h[j+k]) ++j;
    if (j == n-k) logits[256+h[n-k]] = -1e20f;
  }
#endif
}
#endif
#endif // !PIXEL_W2
static int sample(void) {
  norm(weights.final);
#if PIXEL_QPU
  if (!(qactive & QHead) || !qrun(0,QRows,y,logits+256,0))
#endif
  for (int i = 256; i < V; i++) {
    if ((i & 127) == 0) usb_poll();
    logits[i] = dot(weights.embed[i], y, D);
  }
#if PIXEL_W2
  return 259 + recall_pick(logits + 256);
#else
#if PIXEL_PROMPT_CACHE
  recall_prompt();
#endif
  if (PIXEL_SUFFIX) pixel_suffix(&sampler, logits + 256);
#if PIXEL_GUARD
  guard_text();
#endif
  return 259 + pixel_pick(&sampler, logits + 256, V - 256, PIXEL_TEMP,
                          PIXEL_K, PIXEL_PENALTY);
#endif
}
#else
static unsigned seed = 42;
#ifdef HUNDRED
static unsigned generated;
#ifdef WM4_COMPARE
static unsigned wm4_variant, wm4_logits;
#endif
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
#ifdef WM4_COMPARE
  if (wm4_variant) {
    // Logit fingerprint before sampling, including every vocabulary entry.
    for (int i = 0; i < V; i++) {
      unsigned bits;
      __builtin_memcpy(&bits, &logits[i], sizeof bits);
      wm4_logits = (wm4_logits ^ bits) * 16777619u;
    }
    logits[2] = -1e9f;
  }
#endif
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
#endif
#endif

#ifndef HOST_SCORE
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
#if PIXEL_CLOCKS
#include "qpu/clocks.h"
#elif PIXEL_BOOST
#error "PIXEL_BOOST requires PIXEL_CLOCKS"
#endif
#ifdef WM4_COMPARE
#include "ja/hundred/compare.h"
#endif
static void story(const int *prefix, int length) {
  sent = produced = 0;
#ifdef WM4_COMPARE
  wm4_variant = prefix == custom ? wm4_custom : 0;
  wm4_logits = 2166136261u;
  seed = 42;
  if (!wm4_select(wm4_variant)) {
    print("pi-llm / invalid WM4 model\n[done]\n");
    return;
  }
#endif
#if PIXEL_BOOST
  boost_begin();
#endif
#if PIXEL_QPU
  qactive = prefix == custom && custom_cpu ? 0 : qmask;
  qcalls = qtime = 0;
#endif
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
#ifdef PIXEL_A
  print("pi-llm / pixel-a\n");
#else
  print("pi-llm / ja-wm10\n");
#endif
#endif
#elif defined(WHITEMATTER)
  print("pi-llm / ja-wm\n");
#elif defined(JAPANESE)
  print("pi-llm / ja-1M\n");
#else
  print("pi-llm / stories260K\n");
#endif
#ifdef PIXEL_A
#if PIXEL_W2
  remembered = 0;
#else
  pixel_start(&sampler, PIXEL_SEED);
#if PIXEL_GUARD
  quoted = 0;
#endif
  int history[OVERLAP], window_pos = 0;
#endif
  int requested = prefix == custom ? (int)custom_output : 0;
  int token_id = prefix[1];
  print(piece[token_id]);
  prefix++;
  length--;
  int steps = requested ? length - 1 + requested : 112;
#if PIXEL_PROMPT_CACHE && !PIXEL_W2
  source = prefix;
  source_length = length;
#endif
#else
  int token_id = 1, steps = T;
#endif
  for (int pos = 0; pos < steps; pos++) {
    usb_poll();
#if PIXEL_QPU
    if (command == 'r' || command == 'c' || command == 'B' || command == 'G' || command == 'W' || command == 'U')
#else
    if (command == 'r' || command == 'c' || command == 'B')
#endif
      goto finish;
    if (command == 'p') {
      streaming = 1;
      sent = 0;
      command = 0;
    }
#ifdef TEN
    unsigned start = NOW;
#endif
#if PIXEL_W2
    forward(token_id - 3, pos);
    if (pos + 1 < length)
      remember(prefix[pos + 1], length - pos - 1);
#elif defined(PIXEL_A)
    // Rebuild the boundary and all sweeps at the training length. Keep
    // sampler state and outer prompt/response positions across windows.
    if (window_pos == WINDOW) {
      window_pos = 0;
      for (int j = pos - OVERLAP; j < pos; ++j) {
        if (command == 'r' || command == 'c') goto finish;
        forward(history[j % OVERLAP], window_pos++);
      }
    }
    history[pos % OVERLAP] = token_id - 3;
#if PIXEL_GUARD
    if (token_id == OPEN_QUOTE_ID) quoted = 1;
    if (token_id == CLOSE_QUOTE_ID) quoted = 0;
#endif
    forward(token_id - 3, window_pos++);
#else
    forward(token_id, pos);
#endif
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
#ifdef PIXEL_A
    print(s);
#else
    print(s + (pos == 0 && *s == ' '));
#endif
#ifdef HUNDRED
    // A short USB demo, finishing at a sentence boundary when possible.
#ifdef FIXED_BENCH
    if (generated >= MIN_GENERATION)
#elif defined(WM4_COMPARE)
    if (wm4_variant ? generated >= 16 :
        (generated >= 32 || (generated >= MIN_GENERATION && token_id == PERIOD_ID)))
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
#ifdef WM4_COMPARE
  boost_end();
  if (wm4_variant) {
    print("\nwm4 id="); decimal(wm4_variant);
    print(" logits="); decimal(wm4_logits);
    show_clocks();
  }
#endif
#endif
  print("\n[done]\n");
finish:
#if PIXEL_BOOST
  boost_end();
#endif
  return;
}

#ifdef WM4_SD
#include "ja/hundred/offline.h"
#endif
void generate(void) {
  init();
#ifdef WM4
  usb_prepare();
  cache_on();
#ifdef WM4_SD
  offline_status = offline_run();
  // Only start the CDC link after all requests and card transactions.
  // A second boot of a used card goes directly to normal USB service.
  if (offline_status) {
    for (u32 t = NOW; NOW - t < 1000000u;)
      offline_light();
  }
#endif
  usb_init();
  // Stay available for SET_ADDRESS / SET_CONFIGURATION during retries.
  // A missing USB controller (including QEMU) still permits UART boot.
  while (usb_powered && !configured &&
         (usb_attempts < 5 || NOW - usb_started < 4500000u)) {
    usb_poll();
    usb_recover();
  }
#else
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
#if PIXEL_QPU
  qinit();
#endif
#ifdef BENCH_TEST
  benchmark();
  for (;;) {
  }
#endif
#endif
#endif
#if defined(WM4) && !defined(WM4_COMPARE)
  extern const unsigned char wm4_start[], wm4_end[];
  if (!wm4_bind(&weights, wm4_start, wm4_end)) {
    print("pi-llm / invalid WM4 model\n[done]\n");
    for (;;)
      usb_poll();
  }
#endif
#ifdef WM4_SD
  if (!offline_status)
#endif
    story(prompt, sizeof prompt / sizeof *prompt);
  for (;;) {
    usb_poll();
#ifdef WM4
    usb_recover();
#endif
#if PIXEL_QPU
    if (command == 'U') {
      command = 0;
      int ok = install_model();
      sent = produced = 0;
      streaming = 1;
      print(ok ? "pi-llm / model\nok ram1\n[done]\n" :
                 "pi-llm / model\ninvalid transfer\n[done]\n");
    }
    if (command == 'G') {
      command = 0;
      sent = produced = 0;
      streaming = 1;
      print("pi-llm / qpu\nmask="); decimal(qmask);
      print(" error="); decimal(qerror);
      print(" stage="); decimal(qstage);
      print(" ident="); decimal(qid);
      print(" srqcs="); decimal(qstatus);
      print(" fault="); decimal(qfault);
      print(" retries="); decimal(qretries);
      print(" index="); decimal(qindex);
      print(" last_mask="); decimal(qactive);
      print(" calls="); decimal(qcalls);
      print(" us="); decimal(qtime);
      for (int i = 0; i < 2; i++) {
        print(i ? "\ngate" : "\nhead");
        print(" rejected="); decimal(qbad[i]);
        print(" cpu_us="); decimal(qtest[i][0]);
        print(" qpu_us="); decimal(qtest[i][1]);
        print(" max_error_e6="); decimal(qdiff[i]);
      }
#if PIXEL_CLOCKS
      show_clocks();
#endif
      print("\n[done]\n");
    }
#endif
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
