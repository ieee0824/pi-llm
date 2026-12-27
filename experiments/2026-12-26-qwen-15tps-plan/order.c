#include "captured.h"
#define CHECK(c) do { if (!(c)) return __LINE__; } while (0)
u32 test_dispatch(void) {
  const float *q=(const float *)0x06200000;
  const unsigned short *k=(const unsigned short *)0x07000000;
  const unsigned short *v=k+2*4096*64;
  CHECK(hal_q_attention(q,k,v,1,1,0)==12);
  q_initialized=1;
  CHECK(hal_q_attention(q,k,v,1,1,1)==12);
  CHECK(hal_q_attention(q,k,v,0,0,0)==12);
  CHECK(hal_q_attention(q,k,v,0,3,0)==12);
  CHECK(hal_q_attention(q,k+1,v,0,1,0)==12);
  for (u32 n=1;n<=2;n++) {
    CHECK(hal_q_attention(q,k,v,4097-n,n,0)==12);
    for(u32 last=n;last<=4096;last++) {
      CHECK(hal_q_attention(q,k,v,last-n,n,0)==0);
#ifdef QWEN_ATTN_FAN
      CHECK(!q_pending && workers_seen==(n==1?QWEN_ATTN_FAN:12) && sent==q_code_attention);
#else
      CHECK(!q_pending && workers_seen==(n==1?8:12) && sent==q_code_attention);
#endif
      u32 mask=0;
      for(u32 i=0;i<workers_seen;i++) {
        u32 *u=q_uniforms[i];
        u32 h=0,row=0,heads=0;
        if(n==1) {
          CHECK(*u++==0);
#ifdef QWEN_ATTN_FAN
#if QWEN_ATTN_FAN == 10
          static const byte first[]={0,2,7,9,4,5,6,11,12,13};
          heads=i<4?2:1;
#else
          static const byte first[]={0,7,2,3,4,5,6,9,10,11,12,13};
          heads=i<2?2:1;
#endif
          h=first[i];
          CHECK(*u++==(heads==2));
          if (heads==1) CHECK(*u++==1);
#else
          CHECK(*u++==(i<6));
          if(i<6){h=7*(i/3)+2*(i%3);heads=2;}
          else {CHECK(*u++==1);h=(i-6)*7+6;heads=1;}
#endif
        } else {
          u32 group,slot;
#if !defined(QWEN_ATTN_ORDER)
          group=i/3;slot=i%3;
#elif QWEN_ATTN_ORDER==3
          group=i/6+2*(i%2);
          slot=(i%6)/2;
#else
          u32 tri=QWEN_ATTN_ORDER==1 ? i<4 : i>=8;
          u32 j=QWEN_ATTN_ORDER==1 ? (tri?i:i-4) : (tri?i-8:i);
          group=tri?j:j/2;
          slot=tri?0:1+j%2;
#endif
          row=group/2;
          heads=slot?2:3;
          h=7*(group%2)+(slot?1+slot*2:0);
          CHECK(*u++==(heads==3));
          if(heads==2) CHECK(*u++==1);
        }
        CHECK(h+heads<=14 && h/7==(h+heads-1)/7);
        CHECK(*u++==last-n+1+row);
        CHECK(*u++==q_shared(q+1152*row+64*h));
        CHECK(*u++==q_shared(k+(h/7)*4096*64));
        CHECK(*u++==q_shared(v+(h/7)*4096*64));
        CHECK(*u++==q_shared(q_result+896*row+64*h));
        if(heads==2) CHECK(*u++==0);
        u32 bits=((1u<<heads)-1)<<(row*14+h);
        CHECK(!(mask & bits)); mask |= bits;
      }
      CHECK(mask==(1u<<(n*14))-1);
    }
  }
  return 0;
}
