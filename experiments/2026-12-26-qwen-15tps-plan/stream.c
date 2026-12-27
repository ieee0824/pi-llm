#include "captured.h"
#define CHECK(c) do { if (!(c)) return __LINE__; } while (0)
u32 test_dispatch(void) {
  enum { K=4864 };
  const byte *w=(const byte *)0x05010000;
  const float *gate=(const float *)0x08000000;
  struct QJobs j={.count=8};
  for(u32 i=0;i<8;i++) j.bundles[i]=1;
  q_initialized=1;
  for(u32 n=1;n<=2;n++) {
    CHECK(!hal_q_submit_direct(w,w,128*K/2,(const float *)(w+128*K/2),gate,128,K,32,n,K,&j));
#ifdef QWEN_FRINGE
    CHECK(q_pending && workers_seen==8 && sent==(n==1?q_cross1:q_cross2));
    for(u32 i=0;i<8;i++){
      const u32 *u=q_uniforms[i];
      CHECK(u[0]==1 && u[1]==q_shared(q_result+16*i) && u[4]==q_shared(q_input));
      CHECK(u[2]==(((u32)QWEN_READ<<30)|(u32)(w+(i/4)*K*40+(i%4)*64)));
      CHECK(u[5]==4 && u[6]==(n==1?0u:4u) && u[10]==152 && u[13]==K*40);
    }
#else
    CHECK(q_pending && workers_seen==8 && ((sent==q_hint2)==(n==2)));
    if(n==2) {
      for(u32 i=0;i<8;i++){
        const u32 *u=q_uniforms[i];
        CHECK(u[0]==1 && u[4]==q_shared(q_input) && u[10]==152);
        CHECK(u[18]==q_shared(q_input)+256+QWEN_EDGE_HINT*(i%(256/QWEN_EDGE_HINT)));
        CHECK(u[18]+150*256+QWEN_EDGE_HINT<=q_shared(q_input+2*K));
      }
      hal_q_stage_down(gate,n);
      CHECK(q_previous_input_type==q_row_type(2,K));
    }
#endif
    CHECK(!hal_q_wait());
    CHECK(!hal_q_cross(w,w+K*896*5/8,gate,n));
    CHECK(sent==(n==1?q_cross1:q_cross2));
    CHECK(!hal_q_wait());
  }
  return 0;
}
