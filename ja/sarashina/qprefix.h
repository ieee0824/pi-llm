// The edge uses 8 lanes of workers. Concurrently, 4 workers advance the
// first groups of all 768 main rows. After the wait we restart with the
// *same* running FP32 value; no reassociation, no extra weights or sums.
#if !defined(QWEN_ROW_WIDE) || !defined(QWEN_ROW_STAGE) || QWEN_ROW!=2 || \
    !defined(QWEN_LATCH_octave) || !defined(QWEN_EDGE2) || QWEN_SETUP!=3 || \
    QWEN_READ!=2 || QWEN_SUFFIX_READ!=3 || defined(QWEN_CHAIN_DOWN) || \
    defined(QWEN_SPILL) || (defined(QWEN_PING) && !defined(QWEN_CASCADE))
#error Invalid QW41 prefix layout
#endif
enum { QPrefixK=4864, QPrefixMain=768, QPrefixTail=128,
       QPrefixSeeds=2*(QPrefixMain+QPrefixTail),
       QPrefixEnd=QPrefixSeeds+2*QPrefixMain };
#ifdef QWEN_PREFIX
enum { QPrefixAdvance=QWEN_PREFIX*20*768 };
_Static_assert(QWEN_PREFIX==8 || QWEN_PREFIX==12 || QWEN_PREFIX==16 ||
               QWEN_PREFIX==18 || QWEN_PREFIX==20 || QWEN_PREFIX==22 ||
               QWEN_PREFIX==24 || QWEN_PREFIX==28,"prefix group count");
_Static_assert(sizeof(q_start_down)<=4096 && sizeof(q_resume_down)<=4096,"QPU program size");
#endif
_Static_assert(QRowOffset>=2*QPrefixK && QPrefixEnd<=QRows*QBatch,"prefix storage");
_Static_assert(sizeof(q_uniforms[0])>=18*4,"prefix uniforms");

// The two up panels use private result banks. After the last panel is
// consumed, both down jobs write to the start of q_result. Do not reset
// the observable bank while a previous submission still owns its output.
static inline u32 q_prefix_claim(const byte *codes,const float *x) {
  if(q_error) return q_error;
  if(!q_initialized || q_pending || !codes || !x ||
     ((u32)codes&63) || ((u32)x&3) ||
     !q_model_range(codes,(QPrefixMain+QPrefixTail)*(QPrefixK*5/8))) return 12;
#ifdef QWEN_PING
#ifdef QWEN_FEED
  if(q_cascade_source) return 12;
#endif
  q_bank=0;
#endif
  return 0;
}

static inline void q_prefix_begin(const byte *codes,const float *raw,u32 n,u32 groups) {
  const byte *edge=codes+QPrefixMain*(QPrefixK*5/8);
  const u32 alias=(u32)QWEN_READ<<30, strip=QPrefixK*40;
  for(u32 i=0;i<8;i++) {
    // Exactly the same native 64-row strips as a normal down tail.
    u32 *u=q_uniforms[i];
    u[0]=1;
    u[1]=q_shared(q_result+n*QPrefixMain+i*16);
    u[2]=alias | (u32)(edge+(i/4)*strip+(i%4)*64);
    u[3]=u[2]+1024;
    u[4]=q_shared(raw);
    u[5]=u[6]=4;
    u[7]=1;
    u[8]=QPrefixK*4*n;
    u[9]=QPrefixTail*4*n;
    u[10]=QPrefixK/32;
    u[11]=u[12]=1;
    u[13]=u[14]=strip;
    u[15]=u[16]=0;
    u[17]=QPrefixTail*4;
  }
  for(u32 i=0;i<4;i++) {
    u32 *u=q_uniforms[i+8];
    u[0]=3;
    u[1]=q_shared(q_result+n*(QPrefixMain+QPrefixTail)+i*16);
    u[2]=alias | (u32)(codes+i*64);
    u[3]=q_shared(raw);
    u[4]=groups;
    u[5]=QPrefixMain*4;
    u[6]=256u-groups*20*768;
  }
}
static inline void q_prefix_resume(const byte *codes,const float *next,u32 n,u32 groups) {
  for(u32 i=0;i<12;i++) {
    u32 *u=q_uniforms[i];
    u[0]=1;
    u[1]=q_shared(q_result+i*16);
    u[2]=((u32)QWEN_READ<<30) | (u32)(codes+i*64+groups*20*768);
    u[3]=q_shared(next);
    u[4]=QPrefixK/32-groups;
    u[5]=QPrefixMain*4;
    u[6]=q_shared(q_result+n*(QPrefixMain+QPrefixTail)+i*16);
  }
}
static inline int q_prefix_valid(const float *out,u32 n) {
  // Reject missing or invalid stores before using them as TMU inputs.
  if(!out) return 0;
  for(u32 j=n*(QPrefixMain+QPrefixTail);j<n*(2*QPrefixMain+QPrefixTail);j++) {
    u32 bits;
    __builtin_memcpy(&bits,out+j,4);
    if((bits&0x7f800000)==0x7f800000) return 0;
  }
  return 1;
}

#ifdef QWEN_PREFIX
// Same Rust contract and startup comparison as the other fused path.
// Publish the two slices separately. Do not touch a DMA target before
// completion. hal_q_output invalidates lines even with clean-only enabled.
// Only the FFN caller may carry a prepared pair across the two calls.
// Pointer identity alone says nothing about reuse of scratch storage.
static inline int q_prefix_reuse(const float *x, u32 fed) {
#ifdef QWEN_FEED
  return fed && q_previous_input_type==0 && q_row_source==(u32)x &&
         q_raw_n==2 && q_raw_k==QPrefixK && q_raw_stride==QPrefixK;
#else
  (void)x;
  (void)fed;
  return 0;
#endif
}
static u32 q_prefix_down(const byte *codes,const float *x,u32 fed) {
  const u32 status=q_prefix_claim(codes,x);
  if(status) return status;
  q_prepare_input(q_input,x,2,QPrefixK,QPrefixK,1,0,q_prefix_reuse(x,fed));
  q_previous_input_type=0;
  q_raw_tag(x,2,QPrefixK,QPrefixK);
  q_prefix_begin(codes,q_input,2,QWEN_PREFIX);
  q_poison(q_result,QPrefixEnd);
  q_publish();
  q_start(q_start_down,12);
  q_row_prepare(x,QPrefixK,2);
  u32 err=hal_q_wait();
  if(err) return err;
  if(!q_prefix_valid(hal_q_output(QPrefixEnd),2)) return 14;
  q_prefix_resume(codes,q_input+QRowOffset+66*QWEN_PREFIX,2,QWEN_PREFIX);
  q_publish();
  q_start(q_resume_down,12);
  return hal_q_wait();
}
u32 hal_q_chain_down(const byte *codes,const float *x) {
  return q_prefix_down(codes,x,0);
}
#ifdef QWEN_FEED
u32 hal_q_prefix_fed(const byte *codes,const float *x) {
  return q_prefix_down(codes,x,1);
}
#endif
#endif
#ifdef QWEN_SOLO
_Static_assert(QWEN_SOLO==12 || QWEN_SOLO==20 || QWEN_SOLO==28,"single prefix length");
_Static_assert(sizeof(q_first_down)<=4096 && sizeof(q_last_down)<=4096,"single QPU size");
// One token already has the required raw layout, even after the barrier.
u32 hal_q_solo_down(const byte *codes,const float *x) {
  const u32 status=q_prefix_claim(codes,x);
  if(status) return status;
  const float *raw=x;
  if(!q_borrow_single(x,1,QPrefixK)) {
    q_prepare_input(q_input,x,1,QPrefixK,QPrefixK,0,0,0);
    raw=q_input;
  }
  q_previous_input_type=~0u;
  q_prefix_begin(codes,raw,1,QWEN_SOLO);
  q_poison(q_result,QPrefixEnd/2);
  q_publish();
  q_start(q_first_down,12);
  u32 err=hal_q_wait();
  if(err) return err;
  if(!q_prefix_valid(hal_q_output(QPrefixEnd/2),1)) return 14;
  q_prefix_resume(codes,raw+32*QWEN_SOLO,1,QWEN_SOLO);
  q_publish();
  q_start(q_last_down,12);
  return hal_q_wait();
}
#endif
