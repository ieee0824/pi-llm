// ARM checks run against the exact two function bodies used in the image.
#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
static float QALIGN src[4864+32],dst[4864+32];
extern u32 qw_mul_checked(const float *in,float *out,u32 len);
extern u32 qw_copy_checked(const float *in,float *out,u32 len);
static u32 bits(float v) {u32 w;__builtin_memcpy(&w,&v,4);return w;}
static u32 fpscr(void) {u32 w;__asm__ volatile("vmrs %0,fpscr":"=r"(w));return w;}
u32 test_dispatch(void) {
  const float *x=(const float *)0x08000000;
  for(u32 n=8;n<=4864;n+=8) {
    float *a=src+1+(n/8)%8,*b=dst+10-(n/8)%8;
    for(u32 i=0;i<n;i++) a[i]=x[(n+i)%4864];
    a[-1]=b[-1]=77; a[n]=b[n]=88;
    VERIFY(!qw_copy_checked(a,b,n));
    for(u32 i=0;i<n;i++) VERIFY(bits(a[i])==bits(b[i]));
    const u32 prev=fpscr();
    VERIFY(!qw_mul_checked(a,b,n) && fpscr()==prev);
    for(u32 i=0;i<n;i++) {
      VERIFY(bits(a[i])==bits(x[(n+i)%4864]));
      VERIFY(bits(b[i])==bits(a[i]*a[i]));
    }
    VERIFY(a[-1]==77 && b[-1]==77 && a[n]==88 && b[n]==88);
  }
  const u32 invalid[3]={0x7fc00001,0xff800000,0x7f800000};
  for(u32 k=0;k<3;k++) for(u32 j=0;j<64;j++) {
    for(u32 i=0;i<64;i++) {src[i]=2.0f;dst[i]=3.0f;}
    __builtin_memcpy(src+j,invalid+k,4);
    u32 n=(j/8)*8;
    u32 prev=fpscr();
    VERIFY(qw_mul_checked(src,dst,64)==64-n && fpscr()==prev);
    for(u32 i=0;i<64;i++) VERIFY(dst[i]==(i<n?6.0f:3.0f));
    VERIFY(qw_copy_checked(src,dst,64)==64-n);
    for(u32 i=0;i<64;i++) VERIFY(dst[i]==(i<n?2.0f:3.0f));
  }
  return 0;
}
