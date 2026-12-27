// Remap descriptor indices only. The queues do not promise a physical
// unit assignment. An index names its addresses, including the output.
static inline u32 q_panel_index(const u32 *code,u32 workers,u32 i) {
  if (workers!=12 || (code!=q_span1
#ifdef QWEN_STRIPE_PAIR
                       && code!=q_span2
#endif
                       )) return i;
#if QWEN_STRIPE == 1
  return i/3 + 4*(i%3);
#elif QWEN_STRIPE == 2
  return 2*(i/6) + 4*((i/2)%3) + (i&1);
#else
#error Unsupported panel order
#endif
}
