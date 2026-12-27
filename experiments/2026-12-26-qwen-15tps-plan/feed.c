#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
enum { M=4608, F=4864 };
static float QALIGN QSCRATCH gate[2*F+1], reference[2*F];
extern u32 qw_mul_checked(const float *,float *,u32);
static u32 bits(float v){u32 w;__builtin_memcpy(&w,&v,4);return w;}
static u32 fpscr(void){u32 r;__asm__ volatile("vmrs %0,fpscr":"=r"(r));return r;}

u32 test_dispatch(void) {
  const float *input=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  q_initialized=1;
  for (u32 layer=0;layer<24;layer++) {
    const float *x=input+layer*2*(896*2+F)+4*896;
    const float *u=input+((layer+7)%24)*2*(896*2+F)+4*896;
    for (u32 i=0;i<2*F;i++) gate[i]=reference[i]=x[i];
    for (u32 i=0;i<2*M;i++) q_result[i]=u[i];
    gate[2*F]=q_input[2*F]=q_result[2*M]=-83.0f;
    VERIFY(!qw_mul_checked(q_result,reference,M));
    VERIFY(!qw_mul_checked(q_result+M,reference+F,M));
    u32 before=fpscr();
    VERIFY(!hal_q_feed(gate,q_result));
    VERIFY(fpscr()==before && q_previous_input_type==0);
    VERIFY(q_raw_stride==F && q_raw_n==2 && q_row_source==(u32)gate);
    VERIFY(q_input[2*F]==-83.0f && gate[2*F]==-83.0f && q_result[2*M]==-83.0f);
    for(u32 i=0;i<2*F;i++) {
      VERIFY(bits(gate[i])==bits(reference[i]));
      VERIFY(bits(q_input[2*(i%F)+i/F])==bits(reference[i]));
    }
    for (u32 i=0;i<2*M;i++) VERIFY(bits(q_result[i])==bits(u[i]));
    struct QJobs j={.count=8,.reuse_input=1};
    for(u32 i=0;i<8;i++) j.bundles[i]=1;
    // Poison the source only in the harness: the hints must choose the
    // already prepared buffer for an exact tag and reload for a mismatch.
    gate[0]=1.0f;
    VERIFY(!hal_q_submit_direct(w,w,128*F/2,(const float *)(w+128*F/2),gate,128,F,32,2,F,&j));
    VERIFY(q_pending && workers_seen==8 && q_uniforms[0][4]==q_shared(q_input));
    VERIFY(bits(q_input[0])==bits(reference[0]));
    gate[0]=reference[0];
    hal_q_stage_down(gate,2);
    VERIFY(!hal_q_wait() && q_previous_input_type==q_row_type(2,F));
    j.count=12;j.panel=4;
    for(u32 i=0;i<12;i++) j.bundles[i]=4;
    VERIFY(!hal_q_submit_direct(w,w,768*F/2,(const float *)(w+768*F/2),gate,768,F,32,2,F,&j));
    VERIFY(q_pending && workers_seen==12 && q_uniforms[0][3]==q_shared(q_input+QRowOffset));
    VERIFY(!hal_q_wait());
    j.count=8;j.panel=0;
    for(u32 i=0;i<8;i++) j.bundles[i]=1;
    q_input[0]=-80.0f; q_raw_tag(gate,2,F,F); q_previous_input_type=0;
    VERIFY(!hal_q_submit_direct(w,w,128*F/2,(const float *)(w+128*F/2),reference,128,F,32,2,F,&j));
    VERIFY(bits(q_input[0])==bits(reference[0]) && !hal_q_wait());
  }
  VERIFY(hal_q_feed(0,q_result)==12 && hal_q_feed(gate,q_result+16)==12);
  q_pending=8; VERIFY(hal_q_feed(gate,q_result)==12); q_pending=0;
  q_error=10; VERIFY(hal_q_feed(gate,q_result)==12); q_error=0;
#ifndef TEST_STEP
#define TEST_STEP 256
#endif
  const u32 indexes[]={0,7,8,TEST_STEP-1,TEST_STEP,M-1,M,M+7,M+TEST_STEP-1,M+TEST_STEP,
                       2*M-8,2*M-1};
  const u32 bad[]={0x7f800000,0xff800000,0x7fc00001,0xff800001};
  for(u32 k=0;k<4;k++) for(u32 i=0;i<sizeof indexes/sizeof indexes[0];i++) {
    const u32 at=indexes[i];
    __builtin_memcpy(q_result+at,&bad[k],4);
    u32 before=fpscr();
    VERIFY(hal_q_feed(gate,q_result)==14 && fpscr()==before);
    VERIFY(q_previous_input_type==~0u);
    q_result[at]=1;
  }
  return 0;
}
