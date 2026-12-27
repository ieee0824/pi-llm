// Real ARM input selection and launch descriptors, with only QPU
// completion substituted under QEMU.
#include "captured.h"
#define CHECK(e) do { if(!(e)) return __LINE__; } while (0)
static float QALIGN QSCRATCH work[4864+16];
static u32 first[12][18],expected[8][17],bad,fault;

static u32 bits(float f) { u32 b; __builtin_memcpy(&b,&f,4); return b; }

static void prefix_capture(const u32 *code,u32 workers) {
  if(code==q_first_down) {
    if(workers!=12 || q_pending) bad=1;
    for(u32 i=0;i<12;i++) {
      if(q_solo_entry(code,i)!=(i<8?q_code4:code)) bad=2;
      for(u32 j=0;j<18;j++) first[i][j]=q_uniforms[i][j];
    }
    for(u32 j=0;j<1664;j++) if(bits(q_result[j])!=0xffffffffu) bad=3;
    if(fault==1) { q_error=10; return; }
    for(u32 j=768;j<1664-(fault==2);j++) q_result[j]=(float)j;
    if(fault==3) q_result[896]=__builtin_inff();
  } else if(code==q_last_down) {
    if(workers!=12 || q_pending) bad=4;
    for(u32 i=0;i<12;i++) if(q_solo_entry(code,i)!=code) bad=5;
    for(u32 j=0;j<768;j++) if(bits(q_result[j])!=0xffffffffu) bad=6;
    for(u32 j=768;j<1664;j++) if(q_result[j]!=(float)j) bad=7;
    if(fault==4) q_error=10;
  }
}

static u32 trial(const byte *w,const float *x,u32 borrowed) {
  const byte *tail=w+768*4864*5/8;
  struct QJobs jobs={.count=8};
  for(u32 i=0;i<8;i++) jobs.bundles[i]=1;
  CHECK(q_borrow_single(x,1,4864)==(int)borrowed);
  CHECK(!hal_q_submit_direct(tail,tail,128*4864/2,(const float *)(tail+128*4864/2),x,128,4864,32,1,4864,&jobs));
  CHECK(sent==q_code4 && workers_seen==8 && !hal_q_wait());
  for(u32 i=0;i<8;i++) {
    for(u32 j=0;j<17;j++) expected[i][j]=q_uniforms[i][j];
    expected[i][1]+=768*4;
  }
  for(u32 j=0;j<=4864;j++) q_input[j]=73;
  q_result[1664]=71;
  const u32 prev=starts;
#ifdef QWEN_CASCADE
  q_bank=2;
#endif
  CHECK(!hal_q_solo_down(w,x) && !bad && !q_pending && prev+2==starts);
#ifdef QWEN_CASCADE
  CHECK(!q_bank && hal_q_output(896)==q_result);
#endif
  CHECK(q_previous_input_type==~0u && q_input[4864]==73 && q_result[1664]==71);
  const float *raw=borrowed?x:q_input;
  for(u32 j=0;j<4864;j++) {
    CHECK(bits(raw[j])==bits(x[j]));
    if(borrowed) CHECK(q_input[j]==73);
  }
  for(u32 i=0;i<8;i++) for(u32 j=0;j<17;j++) CHECK(first[i][j]==expected[i][j]);
  const u32 alias=(u32)QWEN_READ<<30, jump=QWEN_SOLO*768*20;
  for(u32 i=0;i<4;i++) {
    const u32 *u=first[8+i];
    CHECK(u[0]==3 && u[1]==q_shared(q_result+896+i*16));
    CHECK(u[2]==(alias|(u32)(w+i*64)) && u[3]==q_shared(raw));
    CHECK(u[4]==QWEN_SOLO && u[5]==3072 && u[6]+jump==256);
  }
  for(u32 i=0;i<12;i++) {
    const u32 *u=q_uniforms[i];
    CHECK(u[0]==1 && u[1]==q_shared(q_result+i*16));
    CHECK(u[2]==(alias|(u32)(w+i*64+jump)) && u[3]==q_shared(raw+32*QWEN_SOLO));
    CHECK(u[4]==152-QWEN_SOLO && u[5]==3072 && u[6]==q_shared(q_result+896+i*16));
  }
  return 0;
}

u32 test_dispatch(void) {
  const byte *w=(const byte *)0x05010000;
  const float *input=(const float *)0x08000000;
  CHECK(hal_q_solo_down(w,input)==12);
  q_initialized=1;
  for(u32 l=0;l<24;l++) {
    const float *x=input+2*l*(896*2+4864)+4*896;
    float *dst=work+l%16;
    for(u32 j=0;j<4864;j++) dst[j]=x[j];
    u32 r=trial(w,x,0);
    if(r) return r;
    r=trial(w,dst,1);
    if(r) return r;
  }
  u32 before=starts;
#ifdef QWEN_CASCADE
  q_bank=2;
#endif
  CHECK(!q_prefix_valid(0,1));
  CHECK(hal_q_solo_down(w,0)==12 && hal_q_solo_down(w+4,input)==12);
  CHECK(hal_q_solo_down(w+309012032-64,input)==12 && hal_q_solo_down(0,input)==12);
  q_pending=1;
  CHECK(hal_q_solo_down(w,input)==12 && q_pending);
  q_pending=0;
  q_error=22;
  CHECK(hal_q_solo_down(w,input)==22 && starts==before);
#ifdef QWEN_CASCADE
  CHECK(q_bank==2);
#endif
  for(fault=1;fault<=4;fault++) {
    q_error=0;
    CHECK(hal_q_solo_down(w,input)==((fault==2||fault==3)?14:10));
    before+=1+(fault==4);
    CHECK(starts==before && !q_pending && !bad);
  }
  return 0;
}
