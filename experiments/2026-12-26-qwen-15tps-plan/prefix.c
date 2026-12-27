// Replace only queue submission and completion. The dispatched addresses,
// input builders, output guards and both descriptors are the real ARM ones.
#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
static u32 first[12][18],raw[8][18],main_desc[12][6];
static u32 input[2*4864],packed[2*(4864+152)];
static u32 failed,inject,edges,resumed;
static u32 bits(float v) {
  u32 a;
  __builtin_memcpy(&a,&v,4);
  return a;
}
static void prefix_capture(const u32 *code,u32 workers) {
  if(code==q_start_down) {
    ++edges;
    if(workers!=12 || q_pending) failed=1;
    for(u32 i=0;i<12;i++) {
      if(q_prefix_entry(code,i)!=(i<8?q_cross2:q_start_down)) failed=2;
      for(u32 j=0;j<18;j++) first[i][j]=q_uniforms[i][j];
    }
    for(u32 j=0;j<QPrefixEnd;j++) if(bits(q_result[j])!=0xffffffffu) failed=3;
    if(inject==1) { q_error=10; return; }
    for(u32 j=1536;j<QPrefixEnd-(inject==2);j++) q_result[j]=(float)j;
    if(inject==3) q_result[QPrefixSeeds]=__builtin_inff();
  } else if(code==q_resume_down) {
    ++resumed;
    if(workers!=12 || q_pending) failed=4;
    for(u32 i=0;i<12;i++) if(q_prefix_entry(code,i)!=code) failed=5;
    for(u32 j=0;j<1536;j++) if(bits(q_result[j])!=0xffffffffu) failed=6;
    for(u32 j=1536;j<QPrefixEnd;j++) if(q_result[j]!=(float)j) failed=7;
    if(inject==4) q_error=10;
  }
}
static u32 trial(const byte *w,const float *x) {
  const u32 k=4864, m=768;
  const byte *tail=w+m*k*5/8;
  struct QJobs jobs={0};
  jobs.count=8;
  for(u32 i=0;i<8;i++) jobs.bundles[i]=1;
  VERIFY(!hal_q_submit_direct(tail,tail,128*k/2,(const float *)(tail+128*k/2),x,128,k,32,2,k,&jobs));
  VERIFY(sent==q_cross2 && workers_seen==8 && !hal_q_wait());
  for(u32 i=0;i<8;i++) {
    for(u32 j=0;j<18;j++) raw[i][j]=q_uniforms[i][j];
    raw[i][1]+=2*m*4;
  }
  for(u32 j=0;j<2*k;j++) input[j]=bits(q_input[j]);
  jobs.count=12;
  jobs.panel=4;
  for(u32 i=0;i<12;i++) jobs.bundles[i]=4;
  VERIFY(!hal_q_submit_direct(w,w,m*k/2,(const float *)(w+m*k/2),x,m,k,32,2,k,&jobs));
  VERIFY(sent==q_row2 && workers_seen==12 && !hal_q_wait());
  for(u32 i=0;i<12;i++) for(u32 j=0;j<6;j++) main_desc[i][j]=q_uniforms[i][j];
  const u32 count=2*(k+k/32), before=starts, prev=resumed;
  for(u32 j=0;j<count;j++) packed[j]=bits(q_input[QRowOffset+j]);
  for(u32 j=0;j<=QRowOffset+count;j++) q_input[j]=71.0f;
  for(u32 j=0;j<=QPrefixEnd;j++) q_result[j]=73.0f;
  for(u32 i=0;i<12;i++) for(u32 j=0;j<18;j++) q_uniforms[i][j]=~0u;
  VERIFY(!hal_q_chain_down(w,x));
  VERIFY(!failed && !q_pending && starts==before+2 && sent==q_resume_down);
  VERIFY(resumed==prev+1 && edges==resumed);
  for(u32 i=0;i<8;i++) for(u32 j=0;j<18;j++) VERIFY(first[i][j]==raw[i][j]);
  for(u32 i=0;i<4;i++) {
    const u32 *u=first[i+8];
    VERIFY(u[0]==3 && u[1]==q_shared(q_result+1792+i*16));
    VERIFY(u[2]==main_desc[i][2] && u[3]==q_shared(q_input));
    VERIFY(u[4]==QWEN_PREFIX && u[5]==3072);
    VERIFY(u[6]+QWEN_PREFIX*5*3072u==256);
  }
  for(u32 i=0;i<12;i++) {
    const u32 *u=q_uniforms[i],*ref=main_desc[i];
    VERIFY(u[0]==ref[0] && u[1]==ref[1]);
    VERIFY(u[2]==ref[2]+QWEN_PREFIX*5*3072u);
    VERIFY(u[3]==ref[3]+QWEN_PREFIX*2*33*4);
    VERIFY(u[4]+QWEN_PREFIX==ref[4] && u[5]==ref[5]);
    VERIFY(u[6]==q_shared(q_result+1792+i*16));
  }
  for(u32 j=0;j<2*k;j++) VERIFY(bits(q_input[j])==input[j]);
  for(u32 j=0;j<count;j++) VERIFY(bits(q_input[QRowOffset+j])==packed[j]);
  VERIFY(q_input[QRowOffset+count]==71.0f && q_result[QPrefixEnd]==73.0f);
  VERIFY(q_previous_input_type==q_row_type(2,k) && q_row_source==(u32)x);
  return 0;
}
#ifdef QWEN_FEED
// Check the actual up->down handoff and the fallback when the use
// contract cannot be proved. A normal down call must rebuild even at
// the very same address after a new computation.
static u32 feed_trial(const byte *w,const float *x) {
  enum { k=QPrefixK, body=4608 };
  static float gate[2*k] __attribute__((aligned(64)));
  for (u32 mode=0;mode<7;mode++) {
    for (u32 j=0;j<2*k;j++) gate[j]=x[j];
    for (u32 j=0;j<2*body;j++) q_result[j]=1.0f;
#ifdef QWEN_CASCADE
    q_bank=2;
    q_previous_input_type=q_row_type(2,896);
    q_pending=12;
    VERIFY(!hal_q_cascade_stage(gate,0));
    VERIFY(hal_q_prefix_fed(w,gate)==12 && q_bank==2 && q_pending==12);
    q_pending=0;
    VERIFY(hal_q_prefix_fed(w,gate)==12 && q_bank==2);
    VERIFY(!hal_q_cascade_stage(gate,1));
    VERIFY(q_bank==2 && !q_cascade_source);
#else
    VERIFY(!hal_q_feed(gate,q_result));
#endif
    VERIFY(q_prefix_reuse(gate,1) && !q_prefix_reuse(gate,0));
    if (mode) {
      gate[0]=95.0f;
      switch(mode) {
        case 1: q_previous_input_type=~0u; break;
        case 2: q_row_source=(u32)x; break;
        case 3: q_raw_n=1; break;
        case 4: q_raw_k=896; break;
        case 5: q_raw_stride=k+1; break;
        case 6: break;
      }
      VERIFY(!q_prefix_reuse(gate,mode!=6));
    }
    VERIFY(!(mode==6 ? hal_q_chain_down(w,gate) : hal_q_prefix_fed(w,gate)));
#ifdef QWEN_CASCADE
    VERIFY(q_bank==0 && hal_q_output(1792)==q_result);
#endif
    for (u32 j=0;j<2*k;j++)
      VERIFY(bits(q_input[j])==bits(gate[(j>>1)+(j&1)*k]));
    VERIFY(!failed && !q_pending && !q_prefix_reuse(gate,1));
  }
  return 0;
}
#endif
u32 test_dispatch(void) {
  const float *x=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  const byte *last=(const byte *)0x05000000+309012032-64;
  VERIFY(hal_q_chain_down(w,x)==12);
  q_initialized=1;
  for(u32 l=0;l<24;l++) {
    u32 r=trial(w,x+2*l*(896*2+4864)+4*896);
    if(r) return r;
#ifdef QWEN_FEED
    r=feed_trial(w,x+2*l*(896*2+4864)+4*896);
    if(r) return r;
#endif
  }
  u32 before=starts;
#ifdef QWEN_CASCADE
  q_bank=2;
#endif
  VERIFY(!q_prefix_valid(0,2));
  VERIFY(hal_q_chain_down(last,x)==12 && hal_q_chain_down(w+4,x)==12);
  VERIFY(hal_q_chain_down(0,x)==12 && hal_q_chain_down(w,0)==12);
  VERIFY(hal_q_chain_down(w,(const float *)((const byte *)x+1))==12);
  q_pending=1;
  VERIFY(hal_q_chain_down(w,x)==12 && q_pending==1);
  q_pending=0;
  q_error=22;
  VERIFY(hal_q_chain_down(w,x)==22 && starts==before);
#ifdef QWEN_CASCADE
  VERIFY(q_bank==2);
#endif
  for(inject=1;inject<=4;inject++) {
    q_error=0;
    VERIFY(hal_q_chain_down(w,x)==((inject==2||inject==3)?14:10));
    before+=1+(inject==4);
    VERIFY(starts==before && !q_pending && !failed);
  }
  return 0;
}
