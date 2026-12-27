// Check every field that moves with the grouped weight stride. The code
// under test is the actual HAL, with start/wait captured in the simulator.
#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while (0)
static u32 submit(const byte *w,const float *x,u32 m,u32 n) {
  struct QJobs j={0};
  j.count=12;
  j.panel=8;
  for(u32 i=0;i<12;i++) j.bundles[i]=m/192;
  return hal_q_submit_direct(w,w,m*896/2,(const float *)(w+m*896/2),x,m,896,32,n,896,&j);
}
u32 test_dispatch(void) {
  const float *x=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  const u32 panel=1536*560, step=64*QWEN_CLUSTER;
  CHECK(submit(w,x,1536,1)==12);
  q_initialized=1;
  for(u32 n=1;n<=16;n++) {
    for (u32 j=1;j<=3;j++) {
      const u32 m=1536*j, before=starts;
      const byte *codes=w+(3-j)*panel;
      q_result[QRows*QBatch-1]=88;
      if(n>2 && j==3) {
        CHECK(submit(codes,x,m,n)==12 && !q_pending && starts==before);
        continue;
      }
      q_result[n*m]=77;
      CHECK(!submit(codes,x,m,n));
      CHECK(q_pending==12 && workers_seen==12 && starts==before+1);
      CHECK(q_result[n*m]==77 && q_result[QRows*QBatch-1]==88);
      const u32 width=(n>=9 || ((n+1)&2)==0)?4:2;
      const u32 *program=n==1?q_span1:n==2?q_span2:width==4?q_spanquad:q_spanpair;
      CHECK(sent==program);
      for(u32 i=0;i<12;i++) {
        const u32 *u=q_uniforms[i];
        const u32 offset=i/QWEN_CLUSTER*(panel/(12/QWEN_CLUSTER))+(i%QWEN_CLUSTER)*64;
        const u32 base=(u32)codes+offset;
        CHECK(u[1]==q_shared(q_result+16*i));
        CHECK(offset+(1120-1)*step+64<=panel);
        if(n<=2) {
          CHECK(u[0]==j && u[2]==(0x80000000u|base));
          CHECK(u[3]==q_shared(n==2?q_input+QRowOffset:q_input));
          CHECK(u[4]==28 && u[5]==m*4);
          CHECK(u[6]==step && u[7]+1120*step==panel);
        }else{
          CHECK(u[0]==m/192 && u[2]==(0x40000000u|base));
          CHECK(u[3]==u[2]+32*step);
          CHECK(u[4]==q_shared(q_input) && u[5]==4 && u[6]==panel-7*step);
          CHECK(u[7]==(n+width-1)/width && u[8]==width*896*4 && u[9]==width*m*4);
          CHECK(u[10]==28 && u[13]==step && u[14]==step && u[17]==m*4);
          CHECK(u[18]==8*step && u[19]==40*step && u[20]==16*step);
        }
      }
      CHECK(!hal_q_wait() && !q_pending);
    }
  }
  u32 before=starts;
  CHECK(submit(w+8,x,1536,1)==12 && submit(w,x,1536,17)==12);
  CHECK(submit(w,x,768,1)==12 && submit(w,x,6144,1)==12);
  CHECK(before==starts && !q_pending);
  return 0;
}
