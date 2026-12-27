// Capture the real dispatch code without executing a VideoCore command.
#include "captured.h"
#define CHECK(c) do { if (!(c)) return __LINE__; } while (0)
static float QALIGN QSCRATCH work[2*4864+16];
static u32 bits(float v) {u32 a; __builtin_memcpy(&a,&v,4); return a;}
static u32 project(float *x,u32 n,u32 k,const u32 *code) {
  const byte *w=(const byte *)0x05010000;
  struct QJobs j={0};
  j.count=12;
  j.panel=4;
  for(u32 i=0;i<12;i++) j.bundles[i]=4;
  u32 prior=starts;
  CHECK(!hal_q_submit_direct(w,w,768*k/2,(const float *)(w+768*k/2),x,768,k,32,n,k,&j));
  CHECK(prior+1==starts && sent==code && q_pending==12 && workers_seen==12);
  const float *raw=q_input;
#ifdef QWEN_BORROW_ONE
  raw=x;
#endif
  for(u32 i=0;i<12;i++){
    const u32 *u=q_uniforms[i];
    CHECK(u[0]==1 && u[1]==q_shared(q_result+16*i));
    CHECK((u[2]&0x3fffffffu)==(u32)(w+64*i));
    CHECK(u[3]==q_shared(n==1?raw:q_input+QRowOffset));
    CHECK(u[4]==k/32 && u[5]==4*768);
  }
  if(n==1) {
    CHECK(!q_previous_input_type);
    for(u32 i=0;i<k;i++) CHECK(bits(raw[i])==bits(x[i]));
  } else CHECK(q_previous_input_type==q_row_type(n,k));
  CHECK(!hal_q_wait() && !q_pending);
  return 0;
}
u32 test_dispatch(void) {
  const float *input=(const float *)0x08000000;
  q_initialized=1;
  for(u32 l=0;l<24;l++){
    const float *p=input+2*l*(896*2+4864)+4*896;
    float *x=work+(l%16);
    for(u32 i=0;i<2*4864;i++) x[i]=p[i];
    u32 e=project(x,1,4864,q_ahead8); if(e)return e;
    e=project(x,2,4864,q_row2); if(e)return e;
    e=project(x,1,896,q_plane1); if(e)return e;
    e=project(x,1,4864,q_ahead8); if(e)return e;
    for(u32 i=0;i<2*4864;i++) CHECK(bits(x[i])==bits(p[i]));
  }
  return 0;
}
