// Two-token, QW41 C only. Reserve raw and pre-adjusted inputs before
// publishing the job. No CPU store to either slice until all QPUs stop.
#if !defined(QWEN_ROW_WIDE) || QWEN_ROW!=2 || !defined(QWEN_EDGE2) || \
    !defined(QWEN_LATCH_octave) || defined(QWEN_PING) || QWEN_READ!=2 || QWEN_SUFFIX_READ!=3
#error Invalid QW41 chain layout
#endif
#ifdef QWEN_CHAIN_GATE
static const u32 QALIGN q_chain_gate[] = {
#include "gemv4qwenchaingate.inc"
};
#endif
enum { QChainPanel=24 };
_Static_assert(sizeof(q_uniforms[0]) >= (QChainPanel+6)*sizeof(u32),"two descriptors");
_Static_assert(QRowOffset>=2*4864 && QRows*QBatch>=2*(4608+512),"scratch capacity");

// Same four raw 64-row strips per projection as hal_q_cross. A down
// suffix uses just two strips with a single bundle per worker. Weight
// aliases are restricted to the immutable model validated by the caller.
static inline void q_chain_desc(const byte *main,const byte *tail,
                                const byte *other,u32 down,u32 i) {
  const u32 k=down?4864:896, m=down?768:4608;
  const u32 edge=down?128:512, strip=k*40, first=i/4, lane=i%4;
  const u32 chained=!down || i<8;
  u32 *u=q_uniforms[i], *v=u+(chained?QChainPanel:0);
  if(chained) {
    const u32 bundles=down?1:(first==2?2:3);
    const byte *w=(!down && first==2) ? other+2*strip :
                  tail+first*(down?1:3)*strip;
    u[0]=bundles;
    u[1]=q_shared(q_result+2*m+first*(down?64:192)+lane*16);
    u[2]=((u32)QWEN_READ<<30u) | (u32)(w+lane*64);
    u[3]=u[2]+1024;
    u[4]=q_shared(q_input);
    u[5]=4;
    u[6]=(!down && first==1)?q_shared(other)-q_shared(tail)-4*strip:down?4:0;
    u[7]=1;
    u[8]=k*8;
    u[9]=edge*8;
    u[10]=k/32;
    u[11]=u[12]=1;
    u[13]=u[14]=strip;
    u[15]=u[16]=0;
    u[17]=edge*4;
    u[18]=q_shared(v);
  }
  v[0]=down?1:3;
  v[1]=q_shared(q_result+16*i);
  v[2]=((u32)QWEN_READ<<30u) | (u32)(main+64*i);
  v[3]=q_shared(q_input+QRowOffset);
  v[4]=k/32;
  v[5]=m*4;
}

// Both projections run to completion, including on cancellation. Return
// a status, never an unvalidated DMA address. The caller checks all rows.
static inline u32 q_chain(const u32 *program,const byte *codes,const byte *other,
                          const float *x,u32 down) {
  const u32 k=down?4864:896, m=down?768:4608;
  const u32 len=(down?896:4864)*(k*5/8);
  if(q_error) return q_error;
  if(!q_initialized || q_pending || !codes || !x ||
     (((u32)codes | (u32)other)&63) || ((u32)x&3) ||
     !q_model_range(codes,len) ||
     (!down && (!other || !q_model_range(other,len)))) return 12;
  const byte *tail=codes+m*(k*5/8);
  const byte *up=down?tail:other+m*(k*5/8);
  q_prepare_input(q_input,x,2,k,k,1,0,0);
  q_row_prepare(x,k,2);
  for(u32 i=0;i<12;i++) q_chain_desc(codes,tail,up,down,i);
  q_poison(q_result,2*(m+(down?128:512)));
  q_publish();
  q_start(program,12);
  return hal_q_wait();
}
#ifdef QWEN_CHAIN_DOWN
u32 hal_q_chain_down(const byte *codes,const float *x) {
  return q_chain(q_chain_down,codes,0,x,1);
}
#endif
#ifdef QWEN_CHAIN_GATE
u32 hal_q_chain_gate(const byte *codes,const byte *up,const float *x) {
  return q_chain(q_chain_gate,codes,up,x,0);
}
#endif
