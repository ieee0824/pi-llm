// Each layer reads the boundary at slot 0 plus strictly earlier tokens.
// Write the current token to slot pos+1 only after all five layers finish.
static float sources[L][D], normalized[L][D];

static void rms(float *dst, const float *src, const float *weight, int n) {
  float s = 1 / __builtin_sqrtf(dot(src, src, n) / n + 1e-5f);
  for (int i = 0; i < n; i++)
    dst[i] = src[i] * s * weight[i];
}

static void update_pool(int pos) {
  if (pos + 1 == T)
    return;
  for (int branch = 0; branch < 2; branch++) {
    const Mixer *m = &weights.mix[branch];
    for (int l = 0; l < L; l++)
      rms(normalized[l], sources[l], m->pre, D);
    for (int ch = 0; ch < CHANNELS; ch++) {
      float mixed[D];
      for (int l = 0; l < L; l++) {
        float alpha = m->bias[ch][l];
        // The router reads layers 0,2,4. Its signed weights mix all layers.
        for (int j = 0; j < 3; j++)
          alpha += dot(m->router[ch][l][j], normalized[2 * j], D);
        for (int d = 0; d < D; d++)
          mixed[d] = (l ? mixed[d] : 0.0f) + alpha * normalized[l][d];
      }
      rms(mixed, mixed, m->post, D);
      float *dst = branch ? values[ch][pos + 1] : keys[ch][pos + 1];
      project(K, D, dst, m->proj[ch], mixed);
#if PIXEL_W2
      if (branch && second_pass)
        add_delta(dst, mixed, weights.va[ch], weights.vb[ch], K, 6);
#endif
      if (!branch) {
        for (int i = 0; i < K; i += H)
          rms(dst + i, dst + i, weights.kn[ch], H);
        rotate(dst, K, pos);
      }
    }
  }
}
