// Capture actual driver descriptors. No DMA or inferred external addresses.
#include "captured.h"
#define CHECK(c) do { if (!(c)) return __LINE__; } while(0)
static const byte *emb=(const byte *)0x05000040;
static const float *x=(const float *)0x08000000;
static u32 ids[192];
static u32 direct(const byte *w,u32 m,u32 n) {
  struct QJobs j={.count=12,.panel=4};
  for (u32 i=0;i<12;i++) j.bundles[i]=m/192;
  return hal_q_submit_direct(w,w,m*896/2,(const float *)(w+m*896/2),x,m,896,32,n,896,&j);
}
u32 test_dispatch(void) {
  CHECK(!q_lex_panel(emb-64,768,896) && !q_lex_panel(emb+64,768,896));
  CHECK(!q_lex_panel((const byte *)0xffffffc0,768,896));
  CHECK(!q_lex_panel(emb,768,128) && !q_lex_panel(emb,149761,896));
  CHECK(!q_lex_panel(emb+149760*560,768,896));
  CHECK(!q_lex_panel(emb+768*560,149760,896));
  CHECK(q_lex_panel(emb,149760,896));
  CHECK(direct(emb,768,1)==12 && starts==0);
  q_initialized=1;
  for(u32 j=0;j<195;j++) {
    const byte *w=emb+768*560*j;
    const u32 n=j%16+1;
    const u32 m=j%3==0 && j<191 ? 3840:768;
    const u32 width=(n>=9 || ((n+1)&2)==0)?4:2;
    const u32 before=starts;
    q_result[m*n]=99;
    CHECK(!direct(w,m,n));
    CHECK(starts==before+1 && workers_seen==12 && q_pending==12 && q_result[m*n]==99);
    CHECK(sent==(n==1?q_lex1:n==2?q_lex2:width==4?q_lexquad:q_lexpair));
    for (u32 i=0;i<12;i++) {
      const u32 *u=q_uniforms[i];
      u32 addr=(u32)w+16*i*2240;
      CHECK(u[1]==q_shared(q_result+16*i));
      if (n<=2) {
        CHECK(u[0]==m/768 && u[2]==(0x80000000u|addr));
        CHECK(u[3]==q_shared(q_input) && u[4]==28 && u[5]==4*m);
      }else{
        CHECK(u[0]==m/192 && u[2]==(0x40000000u|addr) && u[3]==u[2]+64);
        CHECK(u[4]==q_shared(q_input) && u[5]==2240 && u[6]==430068);
        CHECK(u[7]==(n+width-1)/width && u[8]==width*896*4 && u[9]==width*m*4);
        CHECK(u[10]==28 && u[13]==4 && u[14]==4 && u[17]==4*m);
        CHECK(u[18]==16 && u[19]==80 && u[20]==32);
      }
    }
    CHECK(!hal_q_wait() && !q_pending);
  }
  // A 768-row output projection elsewhere in the model is not lexical.
  CHECK(!direct(emb+151936*560,768,2) && sent==q_plane2 && !hal_q_wait());
  for (u32 n=1;n<=2;n++) {
    CHECK(!hal_q_probe((const byte*)q_input,x,149760,n));
    CHECK(sent==(n==1?q_rank1:q_rank2));
    for(u32 i=0;i<12;i++) CHECK(q_uniforms[i][2]==q_shared((const byte*)q_input+i*64));
    CHECK(!hal_q_rank(emb,x,149760,n) && !q_pending);
    CHECK(sent==(n==1?q_lexrank1:q_lexrank2));
    for(u32 i=0;i<12;i++) {
      const u32 *u=q_uniforms[i];
      CHECK(u[0]==195 && u[1]==q_shared(q_result+16*i));
      CHECK((u[2]&0x3fffffffu)==(u32)emb+16*i*2240);
      CHECK(u[3]==q_shared(q_input) && u[4]==28 && u[5]==149760*4);
    }
  }
  for (u32 j=0;j<151665;j+=192) {
    for (u32 i=0;i<192;i++) ids[i]=(j+i)%151665;
    CHECK(!hal_q_gather(emb,x,ids) && !q_pending && sent==q_gather);
    for (u32 i=0;i<192;i++) {
      const u32 r=ids[i];
      const u32 offset=r<149760?((r/768*192+r%192)*560+r%768/192)*4:r/64*64*560+r%64*4;
      const u32 stride=r<149760?16:256;
      CHECK(q_addresses[1][i]==stride && offset+139*stride+4<=151936*560);
#ifdef QWEN_READ_PICKED
      CHECK(q_addresses[0][i]==((u32)emb+offset+0x80000000u));
#else
      CHECK(q_addresses[0][i]==q_shared(emb+offset));
#endif
    }
  }
  const u32 before=starts;
  CHECK(hal_q_gather(emb+64,x,ids)==12);
  ids[191]=151665;
  CHECK(hal_q_gather(emb,x,ids)==12 && !q_pending && starts==before);
  CHECK(hal_q_rank(emb,x,149760,3)==12);
  q_error=10;
  CHECK(hal_q_probe(emb,x,768,1)==10 && hal_q_gather(emb,x,ids)==10 && starts==before);
  return 0;
}
