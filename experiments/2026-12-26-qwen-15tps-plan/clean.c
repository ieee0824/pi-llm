// ARM-only control-flow test. This does not model physical cache coherence.
#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while (0)

u32 test_dispatch(void) {
  for (u32 aux=0;aux<64;aux++)
    for (u32 p=0;p<256;p++)
      CHECK(q_clean_allowed(aux,p)==((aux&16)==0 && (p&128) && (p&64)));
  CHECK(!hal_q_publish_modes());
  q_initialized=1;
  for (u32 size=128;size<=2*4608;size+=128) {
    q_result[size]=42;
    q_poison(q_result,size);
    q_publish();
    CHECK(hal_q_publish_modes()==1);
    q_pending=12;
    CHECK(!hal_q_output(size));
    for (u32 i=0;i<size;i++) CHECK(__builtin_isnan(q_result[i]));
    for (u32 i=0;i<size;i++) q_result[i]=(float)(size-i);
    CHECK(hal_q_wait()==0);
    const float *out=hal_q_output(size);
    CHECK(out==q_result);
    for (u32 i=0;i<size;i++) CHECK(out[i]==(float)(size-i));
    CHECK(q_result[size]==42);
  }
  CHECK(!hal_q_output(QRows*QBatch+1));
  q_error=10;
  CHECK(!hal_q_output(128));
  return 0;
}
