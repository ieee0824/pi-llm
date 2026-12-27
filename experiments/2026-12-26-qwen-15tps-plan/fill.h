// Experimental ARM stores. Keep both original quiet NaN encodings and
// the full output coverage, including the scalar remainder for test cases.
static inline void q_trial_fill(float *p,u32 count,u32 bits) {
  const u32 left=count&15;
  count-=left;
  if(count) {
#if TRIAL_FILL==4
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
#elif TRIAL_FILL==16 || TRIAL_FILL==32
    static const u32 QALIGN both[2][16]={
        {[0 ... 15]=0xffffffffu},{[0 ... 15]=0x7fc00000u}};
    __asm__ volatile(
        "vldmia %2,{s0-s15}\n"
#if TRIAL_FILL==32
        "tst %1,#16\n"
        "vstmiane %0!,{s0-s15}\n"
        "subsne %1,%1,#16\n"
        "cmp %1,#0\n"
        "beq 2f\n"
        "1: vstmia %0!,{s0-s15}\n"
        "subs %1,%1,#32\n"
        "vstmia %0!,{s0-s15}\n"
#else
        "1: vstmia %0!,{s0-s15}\n"
        "subs %1,%1,#16\n"
#endif
        "bne 1b\n"
        "2:"
        : "+&r"(p),"+&r"(count)
        : "r"(both[bits==0x7fc00000u])
        : "cc","memory","d0","d1","d2","d3","d4","d5","d6","d7");
#else
#error Unsupported trial
#endif
  }
  for(u32 i=0;i<left;i++) __builtin_memcpy(p+i,&bits,4);
}
static inline void q_poison(float *p,u32 count) {
  q_trial_fill(p,count,0xffffffffu);
}
static inline void q_trial_other(float *p,u32 count) {
  q_trial_fill(p,count,0x7fc00000u);
}
