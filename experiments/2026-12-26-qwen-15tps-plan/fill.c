#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
static float QALIGN work[16384+32];
static u32 fpscr(void) {u32 w;__asm__ volatile("vmrs %0,fpscr":"=r"(w));return w;}
static u32 bits(float f) {u32 w;__builtin_memcpy(&w,&f,4);return w;}
static u32 trial(u32 offset,u32 count) {
  float *p=work+offset+1;
  for(int alternate=0;alternate<2;alternate++){
    u32 want=alternate ? 0x7fc00000u : 0xffffffffu;
    for(u32 i=0;i<count+2;i++) p[(int)i-1]=1.0f;
    u32 before=fpscr();
    if(alternate) {
#ifdef QWEN_FILL_ARM
      q_fill_result(p,count);
#else
      q_trial_other(p,count);
#endif
    }
    else q_poison(p,count);
    VERIFY(fpscr()==before);
    for(u32 i=0;i<count;i++) VERIFY(bits(p[i])==want);
    VERIFY(p[-1]==1.0f && p[count]==1.0f);
  }
  return 0;
}
u32 test_dispatch(void) {
  static const u32 sizes[]={96,128,192,256,384,512,768,896,960,1024,1152,1536,
                            1664,1728,1792,2304,3072,3328,4608,6144,9216,16384};
  for(u32 a=0;a<16;a++) {
    for(u32 n=0;n<=65;n++) {u32 e=trial(a,n);if(e)return e;}
    for(u32 i=0;i<sizeof sizes/sizeof sizes[0];i++) {
      u32 e=trial(a,sizes[i]);if(e)return e;
    }
  }
  return 0;
}
