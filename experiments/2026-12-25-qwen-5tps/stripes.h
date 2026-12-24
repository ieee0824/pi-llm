// Profile memory access only. q_result is discarded after each run.
// The first 4 MB of immutable embedding codes cover even the longest
// 768*4864*5/8 case. q_input is the ordinary static activation workspace.
static const u32 QALIGN q_stripes[] = {
#include "stripes.inc"
};
static u32 q_cost[24];
u32 hal_q_stripes(const byte *head) {
  if (!q_initialized || q_error || q_pending) return 1;
  clean(q_stripes,sizeof q_stripes);
  for(u32 i=0;i<4864;i++) q_input[i]=(float)((int)(i%13)-6)*0.125f;
  const u32 widths[6]={1,2,3,4,6,12};
  for(u32 i=0;i<24;i++) q_cost[i]=0;
  for(u32 r=0;r<5;r++) {
    for(u32 j=0;j<24;j++) {
      u32 idx=(j+7*r)%24;
      u32 k=idx>=12? 4864:896;
      u32 w=widths[idx%6], interleaved=(idx/6)&1;
      u32 bundles=idx>=12?4:20;
      u32 groups=bundles*(k/32);
      for(u32 i=0;i<12;i++){
        u32 first=(i/w)*w*groups;
        u32 lane=i%w;
        u32 *u=q_uniforms[i];
        u[0]=bundles;
        u[1]=q_shared(q_result+i*bundles*16);
        u[2]=q_shared(head+64*(first*(4+interleaved)+lane));
        u[3]=q_shared(head+64*(interleaved?(first*5+4*w+lane):(12*4*groups+first+lane)));
        u[4]=q_shared(q_input);
        u[5]=4;
        u[6]=64*w;
        u[7]=64*w*(1+4*interleaved);
        u[8]=64*w*(1+interleaved);
        u[9]=0;
        u[10]=k/32;
      }
      q_publish();
      q_start(q_stripes,12);
      if(hal_q_wait()) return 2;
      q_cost[idx]+=q_max_us;
    }
  }
  return 0;
}
u32 hal_q_cost(u32 i) {return i<24?q_cost[i]:0;}
