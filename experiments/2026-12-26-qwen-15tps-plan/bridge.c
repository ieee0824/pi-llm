// QPU doorbell/wait only are captured. Exercise the firmware's pair
// conversion, address validation and both O projection job descriptors.
#include "captured.h"
#define CHECK(c) do { if (!(c)) return __LINE__; } while (0)
static float QALIGN QSCRATCH bytes[2*896+48];
static u32 QALIGN src[2*896+48];
static u32 bits(float v) {u32 w;__builtin_memcpy(&w,&v,4);return w;}
extern u32 qw_bridge_o(const u32 *raw,float *input);
static u32 submit(const float *x,u32 m,u32 k,u32 n,u32 reuse,u32 direct) {
  const byte *code=(const byte *)0x05010000;
  struct QJobs j={0};
  j.count=m==128?8:12;
  j.panel=m==128?0:m/192;
  j.reuse_input=reuse;
  j.direct_o=direct;
  for(u32 i=0;i<j.count;i++) j.bundles[i]=m/(16*j.count);
  return hal_q_submit_direct(code,code,m*k/2,(const float *)(code+m*k/2),x,m,k,32,n,k,&j);
}
static u32 tile(float *x, u32 m) {
  u32 workers=m==768?12:8, off=m==768?3:4;
  u32 begin=starts;
  for(u32 i=0;i<1792;i++) q_input[i]=31.f;
  CHECK(!submit(x,m,896,2,0,1));
  CHECK(q_pending && starts==begin+1 && workers_seen==workers);
  for (u32 i=0;i<workers;i++) CHECK(q_uniforms[i][off]==q_shared(x));
  for (u32 i=0;i<1792;i++) CHECK(q_input[i]==31.f);
  CHECK(!hal_q_wait() && !q_pending && !q_raw_n && !q_row_source);
  // A stale "reuse" requesting the same address in normal layout must
  // repack its current values, never borrow the previous pair.
  x[459]=-1111.f;
  CHECK(!submit(x,m,896,2,1,0));
  CHECK(q_pending && starts==begin+2 && workers_seen==workers);
  for (u32 i=0;i<workers;i++) CHECK(q_uniforms[i][off]==q_shared(q_input));
  for (u32 i=0;i<896;i++) {
    CHECK(bits(q_input[2*i])==bits(x[i]));
    CHECK(bits(q_input[2*i+1])==bits(x[i+896]));
  }
  CHECK(!hal_q_wait() && !q_pending);
  return 0;
}
u32 test_dispatch(void) {
  q_initialized=1;
  const float *input=(const float *)0x08000000;
  for(u32 l=0;l<24;l++){
    const float *col=input+2*l*(896*2+4864);
    float *x=bytes+16+l%16;
    u32 *v=src+16+(l*7)%16;
    v[-1]=0xabc;v[1792]=0xdef;
    x[-1]=181.f;x[1792]=239.f;
    for(u32 i=0;i<1792;i++) v[i]=bits(col[i]);
    CHECK(!qw_bridge_o(v,x));
    for(u32 i=0;i<1792;i++){
      // Invert each half-block independently from the assembly.
      u32 r=i%896, lane=(r/32)*32+(r%16)*2+(r%32)/16;
      CHECK(bits(x[2*lane+i/896])==bits(col[i]));
      CHECK(v[i]==bits(col[i]));
    }
    CHECK(v[-1]==0xabc && v[1792]==0xdef && x[-1]==181.f && x[1792]==239.f);
    u32 e=tile(x,768);if(e)return e;
    e=tile(x,128);if(e)return e;
  }
  u32 bad[]={0x7f800000,0xff800000,0x7fc00001,0xff800001};
  float *x=bytes+16;
  x[-1]=117.f;x[1792]=62.f;
  for(u32 i=0;i<1792;i++){
    u32 prev=src[16+i];
    for(u32 j=0;j<4;j++){
      src[16+i]=bad[j];
      CHECK(qw_bridge_o(src+16,x)!=0);
      CHECK(x[-1]==117.f && x[1792]==62.f);
    }
    src[16+i]=prev;
  }
  u32 start=starts;
  CHECK(submit(x,768,896,1,0,1)==12);
  CHECK(submit(x,768,896,2,1,1)==12);
  CHECK(submit(x,768,896,2,0,2)==12);
  CHECK(submit(x,768,4864,2,0,1)==12);
  CHECK(submit(x,1152,896,2,0,1)==12);
  CHECK(submit(x,128,896,3,0,1)==12);
  CHECK(submit(q_input,768,896,2,0,1)==12);
  CHECK(submit(q_result,128,896,2,0,1)==12);
  CHECK(submit((const float *)src,128,896,2,0,1)==12);
  CHECK(submit((const float *)0xfffffffc,128,896,2,0,1)==12);
  CHECK(submit((const float *)((const byte *)x+1),128,896,2,0,1)==12);
  CHECK(!q_pending && starts==start);
  return 0;
}
