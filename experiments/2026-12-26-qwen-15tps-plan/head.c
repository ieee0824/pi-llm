#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while (0)
static u32 run(u32 m,u32 n,int enabled) {
  enum { k=896 };
  const float *x=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  struct QJobs j={.count=12};
  for (u32 i=0;i<12;i++) j.bundles[i]=m/192+(i<m/16%12);
  u32 launches=starts;
  u32 code=hal_q_submit_direct(w,w,m*k/2,(const float *)(w+m*k/2),x,m,k,32,n,k,&j);
  if (n>2 && m>QRows) {
    CHECK(code==12 && !q_pending && starts==launches);
    return 0;
  }
  CHECK(!code);
  CHECK(workers_seen==12 && q_pending);
  CHECK(sent==(enabled?q_cross2:n==1?q_code4:n==2?q_code4_pair:q_code4_quad));
  u32 row=0;
  for(u32 i=0;i<12;i++) {
    u32 *u=q_uniforms[i];
    CHECK(u[0]==j.bundles[i] && u[1]==q_shared(q_result+row+16*(i%4)));
    CHECK(u[2]==q_shared(w+row*(k*5/8)+(i%4)*64));
    CHECK(u[4]==q_shared(q_input) && u[5]==4 && u[6]==(enabled?0:4));
    CHECK(u[10]==k/32 && u[13]==40*k);
    if(n>1) CHECK(u[17]==m*4);
    if(i%4==3) row+=u[0]*64;
  }
  CHECK(row==m && !hal_q_wait());
  return 0;
}
u32 test_dispatch(void) {
  q_initialized=1;
  for(u32 i=0;i<34;i++) {
    u32 m=i==0 ? 2176 : 6656+128*(i-1);
    for (u32 n=1;n<=4;n*=2) {
      u32 r=run(m,n,n==2); if(r)return r;
    }
  }
  return run(6528,2,0)?100:run(10880,2,0);
}
