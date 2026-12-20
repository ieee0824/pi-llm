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
