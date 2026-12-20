// Shared by the ARM firmware and the opt-in Go comparison. IDs are
// relative to the 4096 whole characters (no byte fallback at output).
enum { PIXEL_HISTORY = 1024 };
#ifndef PIXEL_MIN_P
#define PIXEL_MIN_P 0
#endif
typedef struct {
  unsigned rng, count;
  int recent[16];
  unsigned short history[PIXEL_HISTORY];
} PixelSampler;

// Only discount candidates that continue an earlier matching suffix.
// Bound both the search and the discount. Overlapping matches count.
static void pixel_suffix(const PixelSampler *s, float *scores) {
  int n = s->count < PIXEL_HISTORY ? s->count : PIXEL_HISTORY;
  const unsigned short *h = s->history;
  unsigned char longest[4096];
  for (int i = 2; i < n; i++) longest[h[i]] = 0;
  for (int i = 2; i < n; i++) {
    int len = 0;
    while (len < i && len < 7 && h[i-1-len] == h[n-1-len]) ++len;
    if (len < 2) continue;
    // Record the longest match per distinct continuation, not its frequency.
    if (len > longest[h[i]]) longest[h[i]] = len;
  }
  for (int i = 2; i < n; i++) {
    if (longest[h[i]]) scores[h[i]] -= 0.8f * (1u << (longest[h[i]]-2));
    longest[h[i]] = 0;
  }
  for (int k = 1; k <= 4 && 4*k <= n+1; ++k) {
    int j = n-4*k+1;
    while (j < n-k && h[j] == h[j+k]) ++j;
    if (j == n-k) scores[h[n-k]] = -1e20f;
  }
}

static int pixel_pick(PixelSampler *s, float *scores, int n, float temp,
                      int k, float penalty) {
  if (penalty != 1) {
    for (unsigned i = 0; i < s->count && i < 16; ++i) {
      int id = s->recent[i];
      unsigned j = 0;
      while (j < i && s->recent[j] != id) ++j;
      if (j == i)
        scores[id] = scores[id] < 0 ? scores[id] * penalty : scores[id] / penalty;
    }
  }
  int best = 0;
  for (int i = 1; i < n; ++i)
    if (scores[i] > scores[best]) best = i;
  if (temp > 0 && k != 1) {
    // Stable descending insertion for small k. k=0 uses the full vocabulary.
    int top[64];
    if (k > n || k < 0 || k > 64) k = 0;
    if (k) {
      for (int i = 0; i < n; ++i) {
        int j = i < k ? i : k;
        while (j && scores[i] > scores[top[j-1]]) {
          if (j < k) top[j] = top[j-1];
          --j;
        }
        if (j < k) top[j] = i;
      }
    }
    float peak = scores[best], total = 0;
    int size = k ? k : n;
    for (int i = 0; i < size; ++i) {
      int id = k ? top[i] : i;
      scores[id] = exponential((scores[id] - peak) / temp);
      // After subtracting the peak, the maximum unnormalised weight is 1.
      if (scores[id] < PIXEL_MIN_P) scores[id] = 0;
      total += scores[id];
    }
    unsigned r = s->rng ? s->rng : 1;
    r ^= r << 13;
    r ^= r >> 17;
    r ^= r << 5;
    s->rng = r;
    float draw = (r >> 8) * (1.0f / 16777216) * total;
    float cumulative = 0;
    for (int i = 0; i < size; ++i) {
      int id = k ? top[i] : i;
      cumulative += scores[id];
      if (draw < cumulative) {
        best = id;
        break;
      }
    }
  }
  if (s->count < PIXEL_HISTORY) s->history[s->count] = best;
  s->recent[s->count++ % 16] = best;
  return best;
}

// Spread adjacent seeds before the first xorshift draw.
static void pixel_start(PixelSampler *s, unsigned seed) {
  seed ^= seed >> 16;
  seed *= 0x7feb352dU;
  seed ^= seed >> 15;
  seed *= 0x846ca68bU;
  seed ^= seed >> 16;
  s->rng = seed;
  s->count = 0; // Ignore old slots until the current request fills them.
}
