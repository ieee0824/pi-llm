// Run the real ARM staging and submission paths with a captured QPU launch.
#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while (0)
static float QALIGN QSCRATCH pair[2*896+16], ref[2*(896+28)];
static u32 bits(float v) {u32 a; __builtin_memcpy(&a,&v,4);return a;}
static const byte *weights=(const byte *)0x05010000;
static u32 submit(const float *x,u32 rows,u32 k,u32 n,u32 reuse) {
  struct QJobs j={0};
  j.count=12;
  j.panel=rows==4608?8:4;
  j.reuse_input=reuse;
  for (u32 i=0;i<12;i++) j.bundles[i]=rows/192;
  return hal_q_submit_direct(weights,weights,rows*k/2,(const float *)(weights+rows*k/2),x,rows,k,32,n,k,&j);
}
u32 test_dispatch(void) {
  const float *input=(const float *)0x08000000;
  extern void qw_pack_row(float *,const float *,u32,u32);
  q_initialized=1;
  for(u32 l=0;l<24;l++) {
    const float *data=input+2*l*(896*2+4864);
    float *x=pair+(l%16);
    for(u32 i=0;i<2*896;i++)x[i]=data[i];
    for (u32 n=1;n<=2;n++){
      qw_pack_row(ref,x,896,n);
      q_input[QRowOffset+n*924]=47;
      CHECK(!hal_q_cross(weights,weights+4864*896*5/8,x,n));
      CHECK(sent==(n==1?q_cross1:q_cross2) && q_previous_input_type==q_row_type(n,896));
      for (u32 i=0;i<n*924;i++) CHECK(bits(q_input[QRowOffset+i])==bits(ref[i]));
      CHECK(q_input[QRowOffset+n*924]==47);
      CHECK(!q_pending);
      for(u32 pass=0;pass<3;pass++){
        const float *v=pass==2?data+2*896:x;
        if(pass==2)qw_pack_row(ref,v,896,n);
        q_result[4608*n]=89;
        CHECK(!submit(v,4608,896,n,1));
        CHECK(sent==(n==1?q_span1:q_span2) && q_pending==12);
        for(u32 i=0;i<12;i++){
          const u32 *u=q_uniforms[i];
          CHECK(u[0]==3 && u[1]==q_shared(q_result+16*i));
          CHECK(u[3]==q_shared(q_input+QRowOffset) && u[4]==28 && u[5]==4608*4);
        }
        for(u32 i=0;i<924*n;i++)CHECK(bits(q_input[QRowOffset+i])==bits(ref[i]));
        CHECK(q_input[QRowOffset+n*924]==47 && q_result[4608*n]==89);
        CHECK(!hal_q_wait());
      }
      // A raw output projection cannot reuse the packed gate input.
      CHECK(!submit(data+2*896,768,896,n,1));
      CHECK(sent==(n==1?q_plane1:q_plane2) && q_previous_input_type==0);
      CHECK(!hal_q_wait());
      CHECK(!submit(data+4*896,768,4864,1,0));
      CHECK(sent==q_plane1 && q_previous_input_type==0);
      CHECK(!hal_q_wait());
    }
  }
  return 0;
}
