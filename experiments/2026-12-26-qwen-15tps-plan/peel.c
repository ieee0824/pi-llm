// The same HAL descriptors as peel.rs, now inspected after real ARM
// staging. The QPU doorbell and wait are captured by dispatch.sh.
#include "captured.h"
#define CHECK(x) do { if (!(x)) return __LINE__; } while (0)
static u32 run(const byte *w,const float *x,u32 m,u32 n,u32 bank) {
  struct QJobs j={0};
  j.count=12;
  j.panel=8;
  j.bank=bank;
  j.reuse_input=1;
  for(u32 i=0;i<12;i++) j.bundles[i]=m/192;
  return hal_q_submit_direct(w,w,m*896/2,(const float *)w,x,m,896,32,n,896,&j);
}
#ifdef QWEN_FEED
static float QALIGN products[2*4864+1];
static float QALIGN saved[2*(896+896/32)];
#endif
u32 test_dispatch(void) {
  const float *input=(const float *)0x08000000;
  const byte *g=(const byte *)0x05010000;
  const byte *up=g+4864*560;
  CHECK(run(g,input,1536,1,1)==12 && !q_pending);
  q_initialized=1;
  CHECK(run(g,input,1536,1,3)==12 && !q_pending);
  for (u32 layer=0;layer<24;layer++) {
    const float *x=input+2*layer*(2*896+4864);
    for(u32 n=1;n<=2;n++)
#ifdef QWEN_CASCADE
    {
      u32 first=1536;
      const u32 jobs=4;
#else
    for (u32 first=1536;first<=3072;first+=1536) {
      const u32 jobs=3;
#endif
      CHECK(!hal_q_cross(g+4608*560,up+4608*560,x,n) && !q_pending);
      for (u32 step=0;step<jobs;step++) {
        u32 rows=step==0?first:step==1?4608-first:4608;
        u32 bank=step==0?1:step==1?2:0;
        const byte *codes=step==0?g:step==1?g+first*560:up;
#ifdef QWEN_CASCADE
        if(step>=2){
          rows=step==2?3072:1536;
          bank=step==2?1:2;
          if(step==3)codes+=3072*560;
        }
#endif
        float *result=q_result+(bank==2?QBankSize:0);
        float *other=q_result+(bank==2?0:QBankSize);
        other[0]=43;
        other[QBankSize-1]=44;
        result[n*rows]=45;
        CHECK(!run(codes,x,rows,n,bank));
        CHECK(sent==(n==1?q_span1:q_span2) && q_pending==12 && q_bank==bank);
        CHECK(other[0]==43 && other[QBankSize-1]==44 && result[n*rows]==45);
        for(u32 i=0;i<n*rows;i++) CHECK(__builtin_isnan(result[i]));
        for(u32 i=0;i<12;i++) {
          const u32 *u=q_uniforms[i];
          CHECK(u[0]==rows/1536 && u[1]==q_shared(result+16*i));
          CHECK(u[2]==(0x80000000u|(u32)(codes+64*i)));
#ifdef QWEN_CONDENSE
          CHECK(u[3]==q_shared(q_input+QRowOffset));
#else
          CHECK(u[3]==q_shared(n==2?q_input+QRowOffset:q_input));
#endif
          CHECK(u[4]==28 && u[5]==4*rows);
        }
#ifdef QWEN_FEED
        CHECK(!q_cascade_source);
        if(n==2 && step==3){
          for(u32 i=0;i<2*4864;i++)products[i]=(float)(i+1);
          for(u32 i=0;i<2*924;i++)saved[i]=q_input[QRowOffset+i];
          CHECK(hal_q_cascade_stage(products,1)==12);
          q_input[6144]=-5.0f;
          CHECK(!hal_q_cascade_stage(products,0));
          CHECK(q_input[6144]==-5.0f && q_previous_input_type==q_row_type(2,896));
          for(u32 i=0;i<2*924;i++)CHECK(saved[i]==q_input[QRowOffset+i]);
          for(u32 i=0;i<6144;i++)CHECK(q_input[i]==products[(i&1)*4864+i/2]);
        }
#endif
        CHECK(!hal_q_wait() && !q_pending);
#ifdef QWEN_FEED
        if(n==2 && step==3) {
          CHECK(!hal_q_cascade_stage(products,1));
          CHECK(!q_cascade_source && q_raw_n==2 && q_raw_stride==4864 &&
                q_raw_k==4864 && q_row_source==(u32)products && !q_previous_input_type);
          for(u32 i=0;i<2*4864;i++)CHECK(q_input[i]==products[(i&1)*4864+i/2]);
          for(u32 i=0;i<2*924;i++)CHECK(saved[i]==q_input[QRowOffset+i]);
          CHECK(hal_q_cascade_stage(products,1)==12);
          q_previous_input_type=q_row_type(2,896);
          CHECK(!hal_q_cascade_stage(products,0));
          CHECK(hal_q_cascade_stage(products+1,1)==12 && !q_cascade_source);
        }
#endif
      }
    }
  }
  return 0;
}
