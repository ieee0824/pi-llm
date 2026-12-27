#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while(0)
// Verify the program bytes as well as the actual address submitted.
// The base preset also defines QWEN_LATCH_octave and can select fold2.
static const u32 want_down[]={
#ifdef QWEN_WARM_DOWN
#include "gemv4qwenwarm2.inc"
#else
#include "gemv4qwenfold2.inc"
#endif
};
_Static_assert(sizeof(q_row2)==sizeof(want_down), "incorrect paired down kernel");
static u32 verify(const float *x, u32 rows, u32 k, u32 n) {
  const byte *w=(const byte *)0x05010000;
  const int wide=k==896;
  struct QJobs j={0};
  j.count=12;
  j.panel=wide?8:4;
  for(u32 i=0;i<12;i++){
    j.bundles[i]=rows/192;
    q_uniforms[i][6]=0xaaaaaaaa;
  }
  CHECK(!hal_q_submit_direct(w,w,rows*k/2,(const float *)(w+rows*k/2),x,rows,k,32,n,k,&j));
  CHECK(workers_seen==12 && q_pending==12);
  CHECK(sent==(wide?(n==1?q_span1:q_span2):(n==1?q_plane1:q_row2)));
  const u32 base=q_shared(q_input+QRowOffset);
  for(u32 i=0;i<12;i++){
    const u32 *u=q_uniforms[i];
    CHECK(u[0]==rows/(192*j.panel) && u[1]==q_shared(q_result+16*i));
    CHECK((u[2]&0x3fffffffu)==(u32)(w+64*i));
    CHECK(u[3]==(n==1?q_shared(q_input):base));
    CHECK(u[4]==k/32 && u[5]==rows*4);
    if(n==1) continue;
    u32 off=0,count=0;
    if(wide){
#ifdef QWEN_WARM_SPAN
      off=u[6]-base;
      count=QWEN_WARM_SPAN;
#endif
    }else{
#ifdef QWEN_WARM_DOWN
      off=u[6];
      count=16;
#endif
    }
    if(!count) continue;
    CHECK(off==((i%5==4 && count==16)?200:(i%5)*64));
    for(u32 g=0;g<k/32;g++){
      u32 start=264*(g+1==k/32?g:g+1);
      CHECK(start+off+4*count<=start+264 && start+264<=k/32*264);
    }
  }
  CHECK(!hal_q_wait());
  return 0;
}
u32 test_dispatch(void) {
  for(u32 i=0;i<sizeof(q_row2)/sizeof(u32);i++) CHECK(q_row2[i]==want_down[i]);
  const float *input=(const float *)0x08000000;
  q_initialized=1;
  for(u32 l=0;l<24;l++){
    const float *x=input+2*l*(896*2+4864);
    for(u32 n=1;n<=2;n++){
      for(u32 rows=1536;rows<=4608;rows+=1536){
        u32 e=verify(x,rows,896,n); if(e)return e;
      }
      u32 e=verify(x+4*896,768,4864,n); if(e)return e;
    }
  }
  return 0;
}
