// Pixel A/W2. Match PixelWeightedRecallText: the prompt alone provides
// up to 31 (previous normalized state, following dictionary letter) pairs.
enum { RECALL_SLOTS = 31 };
static struct {
  float key[D];
  int id;
} memory[RECALL_SLOTS];
static int remembered;

static void unit_key(float *out) {
  float square = dot(y, y, D);
  float inv = square > 0 ? 1 / __builtin_sqrtf(square) : 0;
  for (int j = 0; j < D; ++j)
    out[j] = y[j] * inv;
}

static void remember(int next, int remaining) {
  // 'remaining' counts prompt tokens, including the one being stored.
  // Bytes from an out-of-vocabulary character consume positions, not slots.
  if (remaining > RECALL_SLOTS || next < 259 || remembered >= RECALL_SLOTS)
    return;
  norm(weights.final);
  unit_key(memory[remembered].key);
  memory[remembered++].id = next - 259;
}

// Natural log for the softmax normalizer in [1,4096]. The mantissa is
// in [1,2), so the expansion of 2*atanh(z) has |z| <= 1/3.
static float log_sum(float sum) {
  union { float f; unsigned u; } a = {.f = sum};
  int power = (int)(a.u >> 23) - 127;
  a.u = (a.u & 0x7fffffu) | 0x3f800000u;
  float z = (a.f - 1) / (a.f + 1), t = z*z;
  return power * 0.69314718f + 2*z*(1 + t*(1.f/3 + t*(1.f/5 +
         t*(1.f/7 + t*(1.f/9 + t*(1.f/11 + t/13))))));
}

// Raw full-character logits in, zero-based character index out. The
// entropy identity log(sum exp(x)) - E[x] needs only one logarithm.
static int recall_pick(float *p) {
  enum { N = V - 256 };
  int best = 0;
  for (int i = 1; i < N; ++i)
    if (p[i] > p[best]) best = i;
  if (!remembered) return best;

  float key[D], similarities[RECALL_SLOTS], closest = -2;
  unit_key(key);
  for (int i = 0; i < remembered; ++i) {
    similarities[i] = dot(key, memory[i].key, D);
    if (similarities[i] > closest) closest = similarities[i];
  }
  float inv_mem = 1 / softmax(similarities, remembered, 12);
  static float mass[N];
  float peak = p[best];
  double sum = 0, moment = 0;
  for (int i = 0; i < N; ++i) {
    if (!(i & 255)) usb_poll();
    float shift = p[i] - peak;
    p[i] = exponential(shift);
    sum += p[i];
    moment += p[i] * shift;
    mass[i] = 0;
  }
  for (int i = 0; i < remembered; ++i)
    mass[memory[i].id] += similarities[i] * inv_mem;

  float inv = (float)(1 / sum);
  float entropy = log_sum((float)sum) - (float)(moment / sum);
  float present = 0, max_mem = 0, overlap = 0;
  for (int i = 0; i < N; ++i) {
    p[i] *= inv;
    if (mass[i] == 0) continue;
    present += p[i];
    if (mass[i] > max_mem) max_mem = mass[i];
    overlap += p[i] < mass[i] ? p[i] : mass[i];
  }
  const float *w = weights.recall;
  float z = w[0] + w[1]*entropy + w[2]*inv + w[3]*present +
            w[4]*closest + w[5]*max_mem + w[6]*overlap;
  float amount = 0.5f / (1 + exponential(-z));
  float high = -1;
  for (int i = 0; i < N; ++i) {
    float score = (1 - amount)*p[i] + amount*mass[i];
    if (score > high) {
      high = score;
      best = i;
    }
  }
  return best;
}
