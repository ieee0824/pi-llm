// QW41 output sentinels. Store 16 words per iteration without using
// VFP registers. A short buffer must not round up into the next panel.
static inline void q_fill_words(float *p,u32 count,u32 bits) {
  const u32 left=count&15;
  count-=left;
  if (count) {
    __asm__ volatile(
        "mov r0,%2\n"
        "mov r1,%2\n"
        "mov r2,%2\n"
        "mov r3,%2\n"
        "1: stmia %0!,{r0-r3}\n"
        "stmia %0!,{r0-r3}\n"
        "subs %1,%1,#16\n"
        "stmia %0!,{r0-r3}\n"
        "stmia %0!,{r0-r3}\n"
        "bne 1b"
        : "+&r"(p),"+&r"(count) : "r"(bits)
        : "cc","memory","r0","r1","r2","r3");
  }
  for (u32 i=0;i<left;i++) __builtin_memcpy(p+i,&bits,4);
}
static inline void q_poison(float *dst,u32 count) {
  q_fill_words(dst,count,0xffffffffu);
}
static inline void q_fill_result(float *dst,u32 count) {
  q_fill_words(dst,count,0x7fc00000u);
}
