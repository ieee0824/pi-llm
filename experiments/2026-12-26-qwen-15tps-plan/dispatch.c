// Semihosted test only. Validate the exact C layouts, separately from
// replaying VC4 instruction streams in the Go interpreter.
#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)

static u32 raw[12][18], main_descriptor[12][6];
static u32 input[2*4864], panel[2*(4864+4864/32)];

static u32 bits(float v) {
  u32 a;
  __builtin_memcpy(&a,&v,4);
  return a;
}

static u32 trial(const float *x,u32 down) {
  const byte *w=(const byte *)0x05010000;
  const byte *up=w+4864*896*5/8;
  const u32 k=down?4864:896, m=down?768:4608;
  const byte *tail=w+m*k*5/8;
  const u32 n=down?8:12, size=2*(m+(down?128:512));
  struct QJobs jobs={0};
  u32 before=starts;
  if(down) {
    jobs.count=8;
    for(u32 i=0;i<8;i++) jobs.bundles[i]=1;
    VERIFY(!hal_q_submit_direct(tail,tail,128*k/2,(const float *)(tail+128*k/2),x,128,k,32,2,k,&jobs));
  } else {
    VERIFY(!hal_q_cross(tail,up+m*k*5/8,x,2));
  }
  VERIFY(starts==before+1 && sent==q_cross2 && workers_seen==n);
  VERIFY(!hal_q_wait());
  for(u32 i=0;i<n;i++) {
    for(u32 j=0;j<18;j++) raw[i][j]=q_uniforms[i][j];
    raw[i][1]+=2*m*4;
  }
  for(u32 j=0;j<2*k;j++) input[j]=bits(q_input[j]);
  jobs.count=12;
  jobs.panel=down?4:8;
  for(u32 i=0;i<12;i++) jobs.bundles[i]=m/192;
  VERIFY(!hal_q_submit_direct(w,w,m*k/2,(const float *)(w+m*k/2),x,m,k,32,2,k,&jobs));
  VERIFY(starts==before+2 && sent==(down?q_row2:q_span2) && workers_seen==12);
  VERIFY(!hal_q_wait());
  for(u32 i=0;i<12;i++) for(u32 j=0;j<6;j++) main_descriptor[i][j]=q_uniforms[i][j];
  const u32 count=2*(k+k/32);
  for(u32 j=0;j<count;j++) panel[j]=bits(q_input[QRowOffset+j]);
  for(u32 j=0;j<=count;j++) q_input[QRowOffset+j]=71.0f;
  for(u32 j=0;j<=2*k;j++) q_input[j]=72.0f;
  for(u32 j=0;j<=size;j++) q_result[j]=73.0f;
  for(u32 i=0;i<12;i++) for(u32 j=0;j<30;j++) q_uniforms[i][j]=~0u;
  q_previous_input_type=0;
  VERIFY(!(down?hal_q_chain_down(w,x):hal_q_chain_gate(w,up,x)));
  VERIFY(!q_pending && starts==before+3 && workers_seen==12);
  VERIFY(sent==(down?q_chain_down:q_chain_gate));
  for(u32 i=0;i<12;i++) {
    const u32 *u=q_uniforms[i];
    const u32 *entry=q_down_entry(sent,i);
    if(i<n) {
      VERIFY(entry==sent);
      for(u32 j=0;j<18;j++) VERIFY(u[j]==raw[i][j]);
      VERIFY(u[18]==q_shared(u+24));
      u+=24;
    } else {
      VERIFY(entry!=sent);
      for(u32 j=0;j<sizeof(q_row2)/4;j++) VERIFY(entry[j]==q_row2[j]);
    }
    for(u32 j=0;j<6;j++) VERIFY(u[j]==main_descriptor[i][j]);
  }
  for(u32 j=0;j<2*k;j++) VERIFY(bits(q_input[j])==input[j]);
  for(u32 j=0;j<count;j++) VERIFY(bits(q_input[QRowOffset+j])==panel[j]);
  for(u32 j=0;j<size;j++) VERIFY(bits(q_result[j])==0xffffffffu);
  VERIFY(q_input[QRowOffset+count]==71.0f);
  // The down input fills the entire raw slice. In that case the next
  // word is the first panel element, already checked against reference.
  VERIFY(2*k==QRowOffset || q_input[2*k]==72.0f);
  VERIFY(q_result[size]==73.0f);
  VERIFY(q_previous_input_type==q_row_type(2,k) && q_row_source==(u32)x);
  return 0;
}

u32 test_dispatch(void) {
  const float *inputs=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  const byte *last=(const byte *)0x05000000+309012032-64;
  VERIFY(hal_q_chain_down(w,inputs)==12);
  q_initialized=1;
  for(u32 l=0;l<24;l++) {
    const float *x=inputs+2*l*(896*2+4864);
    u32 r=trial(x,0);
    if(r) return r;
    r=trial(x+4*896,1);
    if(r) return r;
  }
  const u32 prior=starts;
  VERIFY(hal_q_chain_gate(w,0,inputs)==12);
  VERIFY(hal_q_chain_gate(w,last,inputs)==12);
  VERIFY(hal_q_chain_gate(w+4,w,inputs)==12);
  VERIFY(hal_q_chain_down(last,inputs)==12);
  VERIFY(hal_q_chain_down(0,inputs)==12);
  VERIFY(hal_q_chain_down(w,0)==12);
  VERIFY(hal_q_chain_down(w,(const float *)((const byte *)inputs+1))==12);
  q_pending=1;
  VERIFY(hal_q_chain_gate(w,w,inputs)==12 && q_pending==1);
  q_pending=0;
  q_error=22;
  VERIFY(hal_q_chain_down(w,inputs)==22);
  VERIFY(starts==prior);
  return 0;
}
