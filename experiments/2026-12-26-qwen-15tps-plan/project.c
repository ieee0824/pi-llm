// Test production selection and the staged pair without any GPU access.
#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while (0)
static u32 bits(float v) {u32 a; __builtin_memcpy(&a,&v,4);return a;}
static float QALIGN QSCRATCH pair[896*2+16];
static float QALIGN QSCRATCH expanded[2*(896+28)];
static u32 submit(const float *x,u32 rows,u32 k,u32 n,u32 reuse) {
  const byte *w=(const byte *)0x05010000;
  struct QJobs j={0};
  j.count=rows==128?8:12;
  j.panel=rows==128?0:rows/192;
  j.reuse_input=reuse;
  for (u32 i=0;i<j.count;i++) j.bundles[i]=rows/(16*j.count);
  return hal_q_submit_direct(w,w,rows*k/2,(const float *)(w+rows*k/2),x,rows,k,32,n,k,&j);
}

u32 test_dispatch(void) {
  const float *input=(const float *)0x08000000;
  extern void qw_pack_row(float *,const float *,u32,u32);
  q_initialized=1;
  for(u32 l=0;l<24;l++){
    float *x=pair+(l%16);
    const float *data=input+2*l*(896*2+4864);
    for(u32 i=0;i<2*896;i++) x[i]=data[i];
    qw_pack_row(expanded,x,896,2);
    for(u32 a=0;a<2;a++) {
      u32 rows=a?768:1152;
      q_input[QRowOffset+2*(896+28)]=83;
      q_result[2*rows]=29;
      if(a) {
        CHECK(!submit(x,128,896,2,0));
        CHECK(workers_seen==8 && q_pending && q_previous_input_type==0);
        hal_q_stage_o(x);
        CHECK(q_previous_input_type==q_row_type(2,896));
        for(u32 i=0;i<896;i++) {
          CHECK(bits(q_input[2*i])==bits(x[i]));
          CHECK(bits(q_input[2*i+1])==bits(x[896+i]));
        }
        CHECK(!hal_q_wait());
      }
      CHECK(!submit(x,rows,896,2,a));
      CHECK(sent==(a?q_row2:q_six2) && workers_seen==12);
      CHECK(q_previous_input_type==q_row_type(2,896));
      for(u32 i=0;i<12;i++){
        const u32 *u=q_uniforms[i];
        CHECK(u[0]==1 && u[1]==q_shared(q_result+16*i));
        CHECK(u[3]==q_shared(q_input+QRowOffset) && u[4]==28 && u[5]==rows*4);
      }
      for(u32 i=0;i<2*(896+28);i++) CHECK(bits(q_input[QRowOffset+i])==bits(expanded[i]));
      CHECK(q_input[QRowOffset+2*(896+28)]==83);
      for(u32 i=0;i<2*rows;i++) CHECK(__builtin_isnan(q_result[i]));
      CHECK(q_result[2*rows]==29);
      CHECK(submit(x,rows,896,2,0)==12);
      CHECK(!hal_q_wait());
      CHECK(!submit(x,rows,896,1,0));
      CHECK(sent==(a?q_plane1:q_six1) && q_previous_input_type==0);
      CHECK(q_uniforms[0][3]==q_shared(q_input));
      for(u32 i=0;i<896;i++) CHECK(bits(x[i])==bits(q_input[i]));
      CHECK(!hal_q_wait());
      q_input[QRowOffset]=57;
      hal_q_stage_o(x);
      CHECK(q_input[QRowOffset]==57);
    }
    CHECK(submit(x,1152,864,2,0)==12);
    for(u32 i=0;i<2*896;i++) CHECK(bits(x[i])==bits(data[i]));
  }
  return 0;
}
