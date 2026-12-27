#include "captured.h"
#define CHECK(c) do {if (!(c)) return __LINE__;} while (0)
u32 test_dispatch(void) {
  const u32 *programs[]={q_span1,q_span2,q_spanpair,q_spanquad,
    q_plane1,q_plane2,q_row1,q_row2,q_six1,q_six2,q_cross1,q_cross2};
#if QWEN_STRIPE == 1
  const u32 order[]={0,4,8,1,5,9,2,6,10,3,7,11};
#else
  const u32 order[]={0,1,4,5,8,9,2,3,6,7,10,11};
#endif
  for(u32 p=0;p<sizeof programs/sizeof *programs;p++) {
    for(u32 n=1;n<=12;n++) {
      u32 mask=0;
      for(u32 i=0;i<n;i++) {
        u32 j=q_panel_index(programs[p],n,i);
        CHECK(j<n && !(mask&(1u<<j)));
        mask|=1u<<j;
        u32 change=p==0;
#ifdef QWEN_STRIPE_PAIR
        change|=p==1;
#endif
        CHECK(j==(change && n==12?order[i]:i));
      }
      CHECK(mask==((1u<<n)-1));
    }
  }
  return 0;
}
