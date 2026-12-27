// Use captured ARM descriptors; no accesses to the model address in QEMU.
#include "captured.h"
#define CHECK(c) do { if(!(c)) return __LINE__; } while (0)
static const float *x=(const float *)0x08000000;
static const byte *emb=(const byte *)0x05000040;
static u32 ids[192];

u32 test_dispatch(void) {
  CHECK(q_vocab_alias(emb,896)==0x80000000u);
  CHECK(q_vocab_alias(emb,128)==0x40000000u);
  CHECK(q_vocab_alias(emb-64,896)==0x40000000u);
  CHECK(q_vocab_alias(emb+64,896)==0x40000000u);
  CHECK(q_vocab_alias((const byte *)0x04000000,896)==0x40000000u);
  CHECK(q_vocab_alias((const byte *)0xffffffc0,896)==0x40000000u);
  const byte *sources[]={emb,emb+64,(const byte *)q_input,(const byte *)0x04000000};
  q_initialized=1;
  for(u32 i=0;i<4;i++){
    const byte *c=sources[i];
    u32 rank=0x40000000u, pick=rank;
#ifdef QWEN_READ_RANK
    if(i==0) rank=0x80000000u;
#endif
#ifdef QWEN_READ_PICKED
    if(i==0) pick=0x80000000u;
#endif
    for(u32 n=1;n<=2;n++)for(u32 r=1;r<=195;r++){
      for(u32 tiny=0;tiny<=1;tiny++) {
        u32 before=starts;
        CHECK(!(tiny?hal_q_probe(c,x,768*r,n):hal_q_rank(c,x,768*r,n)));
        CHECK(!q_pending && workers_seen==12 && starts==before+1 && sent==(n==1?q_rank1:q_rank2));
        for(u32 z=0;z<12;z++){
          const u32 *u=q_uniforms[z];
          CHECK(u[0]==r && u[1]==q_shared(q_result+16*z));
          CHECK(u[2]==((tiny?0x40000000u:rank)|(u32)(c+z*64)));
          CHECK(u[3]==q_shared(q_input) && u[4]==(tiny?4:28) && u[5]==r*3072);
        }
      }
    }
    for(u32 base=0;base<151665;base+=192) {
      for(u32 j=0;j<192;j++) ids[j]=(base+j)%151665;
      CHECK(!hal_q_gather(c,x,ids));
      CHECK(!q_pending && workers_seen==12 && sent==q_gather);
      for(u32 j=0;j<192;j++) {
        const u32 r=ids[j], h=r<149760?768:64;
        u32 a=(u32)c + (r/h)*560*h + 4*(r%h);
        CHECK(q_addresses[0][j]==(pick|a) && q_addresses[1][j]==h*4);
        CHECK(a+139*4*h+4<=(u32)c+151936*560);
      }
      for(u32 z=0;z<12;z++) {
        const u32 *u=q_uniforms[z];
        CHECK(u[1]==q_shared(q_result+16*z));
        CHECK(u[2]==q_shared(q_addresses[0]+16*z) && u[3]==q_shared(q_addresses[1]+16*z));
        CHECK(u[4]==q_shared(q_input));
      }
    }
  }
  u32 before=starts;
  ids[191]=151665;
  CHECK(hal_q_gather(emb,x,ids)==12 && hal_q_rank(emb,x,150528,2)==12);
  CHECK(hal_q_rank(emb,x,149760,3)==12 && hal_q_rank(emb+4,x,768,1)==12);
  q_pending=12;
  CHECK(hal_q_probe(emb,x,768,1)==12 && hal_q_gather(emb,x,ids)==12 && q_pending==12);
  q_pending=0;
  q_error=10;
  CHECK(hal_q_gather(emb,x,ids)==10 && hal_q_rank(emb,x,768,1)==10 && starts==before);
  return 0;
}
