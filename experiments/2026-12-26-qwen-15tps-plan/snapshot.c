// Test harness only. Record the actual ARM register writes, uniforms, and
// transformed activations. Host-side VC4 replay populates the real seeds.
#include "captured.h"
static volatile u32 ua[12], pc[12], scratch_reg;
static u32 issued,armed,failed,layer,width,phase;
static float QALIGN QSCRATCH activations[2*QPrefixK];
static const byte *const weights=(const byte *)0x05010000;

static volatile u32 *entry_reg(u32 offset) {
  if(offset==0x434 && !armed && issued<12) {
    armed=1;
    return ua+issued;
  }
  if(offset==0x430 && armed && issued<12) {
    armed=0;
    return pc+issued++;
  }
  if(offset==0x434 || offset==0x430) failed=1;
  return &scratch_reg;
}

static void dump(const volatile void *source,u32 words) {
  static const char digits[]="0123456789abcdef";
  static char line[8*64+2];
  const volatile byte *data=source;
  while(words) {
    u32 n=words<64?words:64;
    for(u32 i=0;i<n;i++) for(u32 j=0;j<4;j++) {
      byte b=data[4*i+3-j];
      line[8*i+2*j]=digits[b>>4];
      line[8*i+2*j+1]=digits[b&15];
    }
    line[8*n]='\n';
    line[8*n+1]=0;
    register u32 op __asm__("r0")=4;
    register const char *s __asm__("r1")=line;
    __asm__ volatile("svc 0x123456" : "+r"(op),"+r"(s) :: "memory","cc");
    data+=4*n;
    words-=n;
  }
}

static u32 record_wait(void) {
  if(q_pending!=12 || issued!=12 || armed || failed || phase>1) return 41;
  const float *raw=(width==1 && (layer&1)) ? activations : q_input;
  const float *input=phase && width==2 ? q_input+QRowOffset : raw;
  const u32 words=phase && width==2 ? 152*66 : width*QPrefixK;
  const u32 hdr[]={0x51505541,layer,width,phase,q_shared(q_result),q_shared(input),words,
    ((u32)QWEN_READ<<30)|(u32)weights,q_shared(q_uniforms),sizeof(q_uniforms[0])};
  dump(hdr,sizeof(hdr)/4);
  dump(ua,12);
  dump(pc,12);
  for(u32 i=0;i<12;i++) dump(q_uniforms[i],18);
  dump(input,words);
  // The target only checks these values for finiteness. Never export the
  // placeholders: the host must supply every seed from the first VC4 job.
  if(!phase) for(u32 i=width*896;i<width*1664;i++) q_result[i]=0.0f;
  issued=q_pending=0;
  phase++;
  return 0;
}

u32 test_dispatch(void) {
  // Preserve the full program inventory even in the negative control:
  // otherwise dead stripping can remove the intended single tail.
  __asm__ volatile("" :: "r"(q_code4));
  q_initialized=1;
  for(layer=0;layer<24;layer++) {
    const float *x=(const float *)0x08000000+layer*(4*896+2*4864)+4*896;
    for(width=1;width<=2;width++) {
      for(u32 j=0;j<width*QPrefixK;j++) activations[j]=x[j];
      phase=0;
      u32 err;
      if(width==1) {
        const float *input=layer&1?activations:x;
        if(q_borrow_single(input,1,4864)!=(int)(layer&1)) return 42;
        err=hal_q_solo_down(weights,input);
      } else if(layer&1) {
        for(u32 j=0;j<2*4608;j++) q_result[j]=1.0f;
        q_bank=2;
        q_previous_input_type=q_row_type(2,896);
        if(hal_q_cascade_stage(activations,0) || hal_q_cascade_stage(activations,1) ||
           !q_prefix_reuse(activations,1)) return 43;
        err=hal_q_prefix_fed(weights,activations);
      } else err=hal_q_chain_down(weights,x);
      if(err || phase!=2 || failed || q_pending) return err?err:44;
    }
  }
  return 0;
}
