// BCM2835 property interface. Buffers occupy entire 32-byte cache lines.
#define QALIGN __attribute__((aligned(64)))
static inline u32 bus(const volatile void *p) { return (u32)p | 0xc0000000u; }
static inline void drain(void) {
  __asm__ volatile("mcr p15,0,%0,c7,c10,4" ::"r"(0) : "memory");
}
static void clean(const volatile void *p, u32 size) {
  for (u32 k = 0; k < size; k += 32)
    __asm__ volatile("mcr p15,0,%0,c7,c10,1" ::"r"((u32)p + k) : "memory");
}
static void discard(const volatile void *p, u32 size) {
  for (u32 k = 0; k < size; k += 32)
    __asm__ volatile("mcr p15,0,%0,c7,c6,1" ::"r"((u32)p + k) : "memory");
  drain();
}
