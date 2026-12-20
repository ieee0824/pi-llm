// Fixed 12-character prefix + 48 sampled tokens. No console traffic inside
// timed region. Reuse the regular sampler and USB polling in forward().
extern void cache_on(void);
extern void cache_off(void);
static void hex32(unsigned n) {
  char buf[10];
  buf[0] = ' ';
  for (int i = 8; i > 0; i--, n >>= 4)
    buf[i] = "0123456789abcdef"[n & 15];
  buf[9] = 0;
  print(buf);
}
static void benchmark(void) {
  unsigned saved = seed;
  sent = produced = 0;
  streaming = 1;
  print("pi-llm / bench-v1\n");
  int reference[48];
  for (int mode = 0; mode < 4; mode++) {
    if (mode == 0)
      cache_off();
    if (mode == 2)
      cache_on();
    use_dual = mode & 1;
    unsigned flags;
    __asm__ volatile("mrc p15,0,%0,c1,c0,0" : "=r"(flags));
    seed = 42;
    int token_id = 1, mismatches = 0;
    const int prefix = sizeof(prompt) / sizeof(*prompt) - 1;
    for (int p = 0; p < prefix; p++) {
      forward(token_id, p);
      token_id = prompt[p + 1];
    }
    unsigned start = NOW;
    for (int i = 0; i < 48; i++) {
      forward(token_id, prefix + i);
      token_id = sample();
      if (!mode)
        reference[i] = token_id;
      if (token_id != reference[i] || token_id <= 2)
        mismatches++;
    }
    unsigned elapsed = NOW - start;
    print("mode");
    hex32(mode);
    hex32(flags);
    hex32(elapsed);
    hex32(mismatches);
    print("\n");
    usb_poll();
  }
  seed = saved;
  print("[done]\n");
}
