// Host-only inverse transform. "dump" is never called for inference. Decode
// coefficients one at a time and stream every field to a SHA-256 writer in Go.
static int dump_matrix(const WM4Matrix *m, int rows, int cols) {
  signed char *out = malloc((size_t)rows * cols);
  if (!out)
    return 0;
  signed char base[F];
  unsigned flat_index = 0;
  int stride = m->parents ? (int)m->parents : rows;
  const unsigned char *p = m->values;
  for (int b = 0; b < stride; ++b) {
    const unsigned char *steps = p;
    for (int r = b; r < rows; r += stride) {
      int changes = 0;
      if (m->rowwise) {
        if (r == b)
          p += cols / 32;
        else
          changes = *p++;
      }
      for (int c = 0; c < cols; c += 32) {
        unsigned step, mode, mask = ~0u;
        if (m->rowwise && r == b) {
          step = steps[c / 32];
          mode = 0;
        } else if (m->rowwise && (!changes || *p != c / 32)) {
          step = steps[c / 32];
          mode = 2;
          mask = 0;
        } else if (m->parents) {
          if (m->rowwise) {
            p++;
            changes--;
          }
          unsigned h = *p++;
          step = h & 31;
          mode = h >> 5;
          if (mode == 2)
            mask = 0;
          else if (mode) {
            mask = wm_word(p);
            p += 4;
          }
        } else {
          int g = (r * cols + c) / 32;
          step = m->step[g];
          mode = m->mask ? 1 : 0;
          if (m->mask)
            mask = wm_word(m->mask + 4 * g);
        }
        unsigned width = mode == 3 ? 1 : mode == 4 ? 2 : 4;
        unsigned bit = m->parents ? 0 : flat_index;
        for (int j = 0; j < 32; ++j) {
          int v = 0;
          if ((mask >> j) & 1) {
            unsigned val = (p[bit / 8] >> (bit % 8)) & ((1u << width) - 1);
            bit += width;
            if (width == 4) {
              v = (int)val - (val >= 8 ? 16 : 0);
              if (v == -8 || (mode && !v))
                goto fail;
            } else
              v = (val & 1 ? -1 : 1) * (int)(1 + val / 2);
          }
          if (mode >= 2)
            v += base[c + j];
          if (v < -7 || v > 7)
            goto fail;
          if (r == b)
            base[c + j] = (signed char)v;
          out[r * cols + c + j] = (signed char)(v * (int)step);
        }
        if (m->parents)
          p += (bit + 7) / 8;
        else
          flat_index = bit;
      }
    }
  }
  if (fwrite(out, cols, rows, stdout) != (size_t)rows)
    goto fail;
  free(out);
  return fwrite(m->scale, sizeof(float), rows, stdout) == (size_t)rows;
fail:
  free(out);
  return 0;
}

static int dump_model(void) {
#define DUMP_FP(f)                                                             \
  if (fwrite(&weights.f, 1, sizeof weights.f, stdout) != sizeof weights.f)     \
  return 1
#define DUMP_MAT(f, r, c, e)                                                   \
  if (!dump_matrix(&weights.f, r, c))                                          \
  return 1
  WM4_FIELDS(DUMP_FP, DUMP_MAT);
#undef DUMP_MAT
#undef DUMP_FP
  return fflush(stdout) != 0;
}
