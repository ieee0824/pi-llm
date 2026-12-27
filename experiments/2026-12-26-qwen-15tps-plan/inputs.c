// Same captured production HAL as dispatch.c. Do not link into firmware.
#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
static float QALIGN QSCRATCH work[2*4864+64];
static u32 bits(float v) {u32 w;__builtin_memcpy(&w,&v,4);return w;}

static u32 one(const float *x,u32 k,u32 m,u32 panel,u32 reuse,int eligible) {
  const byte *w=(const byte *)0x05010000;
  struct QJobs j={0};
  j.count=panel?12:8;
  j.panel=panel;
  j.reuse_input=reuse;
  for(u32 i=0;i<j.count;i++) j.bundles[i]=m/(16*j.count);
  u32 prior=starts;
  q_input[0]=73.0f;
  VERIFY(!hal_q_submit_direct(w,w,m*k/2,(const float *)(w+m*k/2),x,m,k,32,1,k,&j));
  VERIFY(prior+1==starts && q_pending && workers_seen==j.count);
  for(u32 i=0;i<j.count;i++) {
    VERIFY(q_uniforms[i][panel?3:4]==q_shared(eligible?x:q_input));
  }
  if(eligible) { VERIFY(q_input[0]==73.0f); }
  else for(u32 i=0;i<k;i++) VERIFY(bits(q_input[i])==bits(x[i]));
  VERIFY(!hal_q_wait() && !q_pending);
  return 0;
}

u32 test_dispatch(void){
  const float *input=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  const byte *up=w+4864*896*5/8;
  q_initialized=1;
  VERIFY(!q_borrow_single(q_result,1,4864) && !q_borrow_single(q_input,1,896));
  VERIFY(!q_borrow_single(input,1,896) && !q_borrow_single(work,2,896));
  VERIFY(!q_borrow_single(work,1,0) && !q_borrow_single(work,1,4865));
  VERIFY(!q_borrow_single((const float *)0xfffffffcu,1,896));
  VERIFY(!q_borrow_single((const float *)((const byte *)work+1),1,896));
  extern byte __runtime_end[];
  VERIFY(!q_borrow_single((const float *)((u32)__runtime_end-4),1,896));
  for(u32 layer=0;layer<24;layer++) {
    float *x=work+(layer%16);
    const float *pair=input+2*layer*(896*2+4864)+4*896;
    for(u32 j=0;j<2*4864;j++) x[j]=pair[j];
    VERIFY(q_borrow_single(x,1,896) && q_borrow_single(x,1,4864));
    u32 r=one(x,896,1152,6,0,1);if(r)return r;
    VERIFY(!hal_q_cross(w,up,x,1));
    for(u32 i=0;i<12;i++) VERIFY(q_uniforms[i][4]==q_shared(x));
    r=one(x,896,4608,8,1,1);if(r)return r;
    r=one(x,4864,128,0,0,1);if(r)return r;
    r=one(x,4864,768,4,1,1);if(r)return r;
    r=one(pair,4864,768,4,0,0);if(r)return r;
    VERIFY(!hal_q_cross(w,up,x,2));
    for(u32 i=0;i<12;i++) VERIFY(q_uniforms[i][4]==q_shared(q_input));
    for(u32 n=16;n<=4864;n+=16){
      u32 stride=4864+layer%16;
      q_input[n*2]=-73.0f;
      q_prepare_input(q_input,x,2,n,stride,1,0,0);
      VERIFY(q_input[n*2]==-73.0f);
      for(u32 i=0;i<n;i++){
        VERIFY(bits(q_input[2*i])==bits(x[i]));
        VERIFY(bits(q_input[2*i+1])==bits(x[i+stride]));
      }
    }
    for(u32 i=0;i<2*4864;i++)VERIFY(bits(x[i])==bits(pair[i]));
  }
  return 0;
}
