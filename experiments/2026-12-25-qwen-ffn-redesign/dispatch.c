// Linked into a standalone QEMU ARM1176 executable, never into firmware.
// Include a private copy with the doorbell and completion replaced.
#include "captured.h"
#ifndef QWEN_SUFFIX_READ
#define QWEN_SUFFIX_READ 0
#endif

#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
static const u32 *sent;
static unsigned starts;
static u32 sent_workers;
static void capture(const u32 *code,u32 workers) {
  q_pending=1;
  sent=code;
  sent_workers=workers;
  ++starts;
}

static inline u32 fp_mode(void) {
  u32 value;
  __asm__ volatile("vmrs %0,fpscr":"=r"(value) : : "memory");
  return value & 0x07f70000;
}
static u32 trial(const float *x,u32 n,u32 m,u32 k,int reuse,int panel) {
  const u32 rows=panel?12:8;
  const byte *w=(const byte *)0x05010000;
  const float *s=(const float *)(w+m*k/2);
  struct QJobs jobs;
  jobs.count=rows;
  jobs.panel=panel?4:0;
#ifdef QWEN_ROW_WIDE
  if(panel && k==896 && m%1536==0) jobs.panel=8;
#endif
#ifdef QWEN_ROW192
  if(panel && ((k==896 && (m==2304 || m==4608))||(k==4864 && m==768))) jobs.panel=1;
#endif
  jobs.reuse_input=reuse;
  for(u32 i=0;i<rows;i++) jobs.bundles[i]=m/(16*rows);
  u32 prior=starts;
  int selected=panel && (QWEN_ROW & n) && n<=2 &&
               ((k==896 && m==4608)||(k==4864 && m==768));
#ifdef QWEN_ROW_UP
  if(k==4864) {
    jobs.panel=panel?4:0;
    selected=0;
  }
#endif
  const int scheduled=selected;
#ifdef QWEN_LATCH_penta
  selected=0;
#endif
  u32 width=n<=2?n:(n==5||n==6?2:4);
  u32 padded=(n+width-1)/width*width;
  u32 limit=padded*k+(selected?n*(k/32):0);
  const u32 guard=0x428e0000;
  float *buf=q_input+(selected?QRowOffset:0);
  __builtin_memcpy(buf+limit,&guard,4);
  u32 mode=fp_mode();
  VERIFY(!hal_q_submit_direct(w,w,m*k/2,s,x,m,k,32,n,k,&jobs));
  VERIFY(fp_mode()==mode);
  VERIFY(starts==prior+1 && rows==sent_workers);
  VERIFY(q_pending && buf[limit]==71.0f);
#ifdef QWEN_FETCH_oct
  if(selected && m==4608 && k==896) VERIFY(sent==(n==1?q_oct1:q_oct2));
  else
#endif
#ifdef QWEN_ROW_WIDE
  if(jobs.panel==8) VERIFY(sent==(n==1?q_span1:n==2?q_span2:width==4?q_spanquad:q_spanpair));
  else
#elif defined(QWEN_LATCH_octave)
  if(scheduled && m==4608 && k==896) VERIFY(n==2 && sent==q_octave2);
  else
#endif
  VERIFY(scheduled ? sent==(n==1?q_row1:q_row2) : sent!=q_row1 && sent!=q_row2);
#ifdef QWEN_EDGE2
  if (!panel) {
    VERIFY((sent==q_cross2)==(k==4864 && n==2));
    if (sent==q_cross2) for(u32 i=0;i<8;i++) {
      const u32 *u=q_uniforms[i];
      VERIFY(u[0]==1 && u[1]==q_shared(q_result+16*i));
      const u32 alias=(QWEN_SUFFIX_READ & 2)?0x80000000u:0x40000000u;
      VERIFY(u[2]==(alias | (u32)(w+(i/4)*k*40+64*(i%4))));
      VERIFY(u[4]==q_shared(q_input) && u[5]==4 && u[10]==152);
      VERIFY(u[13]==40*k && u[17]==512);
    }
  }
#endif
  if(panel && n<=2) {
    for(u32 i=0;i<12;i++) {
      const u32 *u=q_uniforms[i];
      u32 bundles=m/768;
#ifdef QWEN_ROW_WIDE
      if(jobs.panel==8) bundles/=2;
#elif defined(QWEN_LATCH_octave)
      if(scheduled && m==4608 && k==896){
        bundles/=2;
        VERIFY(u[6]==u[2]+768*896*5/8);
      }
#endif
      VERIFY(u[0]==bundles && u[1]==q_shared(q_result+16*i));
      VERIFY(u[2]==(0x80000000u|(u32)(w+64*i)));
      VERIFY(u[3]==q_shared(buf) && u[4]==k/32 && u[5]==4*m);
#ifdef QWEN_LATCH_warm
      if(scheduled) VERIFY(u[6]==(i%5==4?200:64*(i%5)));
#endif
    }
  }
#ifdef QWEN_ROW_WIDE
  if(jobs.panel==8 && n>2){
    for(u32 i=0;i<12;i++){
      const u32 *u=q_uniforms[i];
      VERIFY(u[0]==m/192 && u[2]==q_shared(w+64*i));
      VERIFY(u[3]==u[2]+3072*8 && u[4]==q_shared(buf));
      VERIFY(u[6]==k*960-7*768 && u[13]==768 && u[14]==768);
    }
  }
#endif
#ifdef QWEN_ROW192
  if(jobs.panel==1 && n>2) {
    VERIFY(sent==(width==4?q_contquad:q_contpair));
    for(u32 i=0;i<12;i++){
      const u32 *u=q_uniforms[i];
      VERIFY(u[0]==m/192 && u[2]==q_shared(w+64*i));
      VERIFY(u[3]==u[2]+3072 && u[4]==q_shared(buf));
#ifdef QWEN_FETCH_linear
      VERIFY(u[6]==k*480-46080 && u[13]==15360 && u[14]==15360);
#else
      VERIFY(u[6]==k*120 && u[13]==768 && u[14]==768);
#endif
    }
  }
#endif
#if defined(QWEN_ROW_STAGE) && !defined(QWEN_ROW_UP)
  if(!panel && k==4864) {
    u32 before=packs;
    hal_q_stage_down(x,n);
    VERIFY(packs==before+!!(QWEN_ROW & n) && q_pending && fp_mode()==mode);
    if(QWEN_ROW & n) VERIFY(q_row_source==(u32)x && q_previous_input_type==q_row_type(n,k));
    else VERIFY(q_previous_input_type==0);
  }
#endif
  // Raw data must still be intact after preparing the main projection.
  for(u32 a=0;a<padded;a++) {
    for(u32 g=0;g<k;g+=32){
      const float *expected=(const float *)0x08200000;
      u32 first=((u32)x-0x08000000)/4;
      for(u32 j=0;j<32;j++){
        float v=x[(a<n?a:n-1)*k+g+j];
        float scale=selected&&(j&4)?0.0625f:1.0f;
        u32 index=a/width*width*k+(g+j+(selected?g/32:0))*width+a%width;
        VERIFY(buf[index]==v*scale);
      }
      if(selected) VERIFY(buf[(g+g/32+32)*n+a]==expected[(first+a*k+g)/32]);
    }
  }
  VERIFY(!hal_q_wait() && !q_pending);
  return 0;
}

#ifdef QWEN_SPILL
static u32 test_spill(const byte *w,const float *x) {
  extern void qw_merge_spill(float *,const float *);
  const float *fixture=(const float *)0x08400000;
  u32 mode=fp_mode(),before=starts;
  q_error=0;
#ifdef QWEN_SPILL8
  for (u32 v=0;v<4;v++) {
    q_spill_vpm=v;
    VERIFY(hal_q_spill(w,x)==12 && starts==before);
  }
  q_spill_vpm=4;
#endif
  q_initialized=0;
  VERIFY(hal_q_spill(w,x)==12);
  q_initialized=1;
  VERIFY(hal_q_spill(w+1,x)==12 && hal_q_spill(w,0)==12);
  VERIFY(hal_q_spill((const byte *)0x04000000,x)==12);
  VERIFY(hal_q_spill((const byte *)(0x05000000+309012032-64),x)==12);
  q_error=10;
  VERIFY(hal_q_spill(w,x)==10 && starts==before);
  q_error=0;
  for(u32 l=0;l<24;l++,fixture+=12800,x+=4*896+2*4864) {
    float output[2*896+2];
    for(u32 i=0;i<2*896+2;i++)output[i]=-42.0f;
    q_result[256]=q_result[2047]=q_result[14336]=-1.0f;
    VERIFY(!hal_q_spill(w,x) && sent==q_spill2 && sent_workers==12 && q_pending);
    VERIFY(hal_q_spill(w,x)==12 && starts==before+l+1);
    VERIFY(q_result[256]==-1 && q_result[2047]==-1 && q_result[14336]==-1);
    for(u32 i=0;i<14336;i++) if(i<256 || i>=2048) VERIFY(__builtin_isnan(q_result[i]));
    for(u32 i=0;i<4864;i++)VERIFY(q_input[2*i]==x[i] && q_input[2*i+1]==x[4864+i]);
    for(u32 i=0;i<12;i++) {
      const u32 *u=q_uniforms[i];
      VERIFY(q_spill_entry(q_cross2,i)==q_cross2);
      VERIFY(q_spill_entry(sent,i)==(i<8?q_cross2:q_spill2));
      VERIFY(u[0]==(i<8?1:2) && u[10]==(i<8?104:48));
      VERIFY(u[1]==q_shared(q_result+(i<8?16*i:2048+(i-8)*1536)));
      VERIFY(u[2]==q_shared(w+(i<8?i/4*194560:133120)+64*(i%4)));
      VERIFY(u[4]==q_shared(q_input+(i<8?0:6656)));
      VERIFY(u[5]==4 && !u[6] && u[13]==194560 && u[17]==512);
    }
    hal_q_stage_down(x,2);
    VERIFY(!hal_q_wait() && q_previous_input_type==q_row_type(2,4864));
    for(u32 i=0;i<256;i++)output[1+768+i%128+896*(i/128)]=fixture[i];
    qw_merge_spill(output+769,fixture+256);
    VERIFY(fp_mode()==mode);
    for(u32 i=0;i<256;i++) {
      const float a=output[1+768+i%128+896*(i/128)],b=fixture[12544+i];
      u32 av,bv;
      __builtin_memcpy(&av,&a,4);
      __builtin_memcpy(&bv,&b,4);
      VERIFY(av==bv);
    }
    for(u32 i=0;i<768;i++)VERIFY(output[1+i]==-42 && output[897+i]==-42);
    VERIFY(output[0]==-42 && output[1793]==-42);
  }
  return 0;
}
#endif
u32 test_dispatch(void) {
  const float *inputs=(const float *)0x08000000;
  const byte *w=(const byte *)0x05010000;
  struct QJobs broken={.count=12,.panel=4};
  q_initialized=1;
  extern unsigned char __model_start[];
  VERIFY(q_model_range(__model_start,309012032));
  VERIFY(q_model_range(__model_start+309012032-64,64));
  VERIFY(!q_model_range(__model_start+309012032-64,65));
  VERIFY(!q_model_range((byte *)((u32)__model_start-64),64));
  VERIFY(!q_model_range(__model_start,0) && !q_model_range(__model_start,309012033));
#if (QWEN_SUFFIX_READ & 1)
  VERIFY(q_pair_alias(w,w,2)==0x80000000u && q_pair_alias(w,w,3)==0x40000000u);
  VERIFY(q_pair_alias((byte *)0x4000,w,2)==0x40000000u);
  VERIFY(q_pair_alias(w,(byte *)0x4000,2)==0x40000000u);
#endif
  for(u32 n=1;n<=2;n++) {
    for(u32 l=0;l<24;l++) {
      const float *x=inputs+2*l*(896*2+4864);
      const float *h=x+4*896;
      u32 r;
      u32 baseline=packs, prev=overlap;
#ifdef QWEN_ROW_STAGE
      VERIFY(!hal_q_cross(w,w+256*896*5/8+64,x,n));
      VERIFY(sent==(n==1?q_cross1:q_cross2) && sent_workers==12 && !q_pending);
      for(u32 i=0;i<12;i++) {
        const u32 *u=q_uniforms[i];
        const u32 alias=(QWEN_SUFFIX_READ & 1)?0x80000000u:0x40000000u;
        const u32 strip=896*40;
        VERIFY(u[2]==(alias|(u32)(w+(i/4)*3*strip+64*(i%4)+(i>=8?64:0))));
        VERIFY(u[1]==q_shared(q_result+16*i+(i/4)*128));
        VERIFY(u[3]==u[2]+1024 && u[6]==(i/4==1?64:0));
      }
      VERIFY(packs==baseline+!!(QWEN_ROW & n) && overlap==prev+!!(QWEN_ROW & n));
      for(u32 j=0;j<896;j++)for(u32 i=0;i<n;i++)
        VERIFY(q_input[j*n+i]==x[i*896+j]);
#else
      if((r=trial(x,n,128,896,0,0)))return r;
#endif
      if((r=trial(x,n,4608,896,1,1)))return r;
      if((r=trial(x,n,4608,896,1,1)))return r;
#ifdef QWEN_ROW_UP
      if((r=trial(h,n,768,4864,0,1)))return r;
      if((r=trial(h,n,128,4864,1,0)))return r;
      VERIFY(packs==baseline+1 && overlap==prev+1);
#elif defined(QWEN_ROW_STAGE)
      if((r=trial(h,n,128,4864,0,0)))return r;
      if((r=trial(h,n,768,4864,1,1)))return r;
      VERIFY(packs==baseline+2*!!(QWEN_ROW & n) && overlap==prev+2*!!(QWEN_ROW & n));
#else
      if((r=trial(h,n,768,4864,0,1)))return r;
      if((r=trial(h,n,128,4864,1,0)))return r;
#ifdef QWEN_LATCH_penta
      VERIFY(packs==baseline && overlap==prev);
#else
      VERIFY(packs==baseline+2*!!(n & QWEN_ROW) && overlap==prev);
#endif
#endif
      if((r=trial(x,n,768,896,0,1)))return r;
    }
  }
  // Prefill never gets the decode ABI. Check both packet widths and pads.
  u32 r;
  for (u32 n=3;n<=16;n++) {
    if((r=trial(inputs,n,768,4864,0,1)))return r;
    #ifdef QWEN_ROW_WIDE
    if((r=trial(inputs,n,1536,896,0,1)))return r;
#else
    if((r=trial(inputs,n,2304,896,0,1)))return r;
#endif
  }
  u32 before=starts;
  VERIFY(hal_q_submit_direct(w,w,768*4864/2,(const float *)w,inputs,768,4864,32,2,4864,&broken)==12);
  q_pending=1;
  VERIFY(hal_q_submit_direct(w,w,768*4864/2,(const float *)w,inputs,768,4864,32,2,4864,&broken)==12);
  q_pending=0;
  q_error=22;
  VERIFY(hal_q_submit_direct(w,w,768*4864/2,(const float *)w,inputs,768,4864,32,2,4864,&broken)==22);
  VERIFY(starts==before && starts==24*2*6+28);
#if defined(QWEN_ROW_STAGE) && !defined(QWEN_ROW_UP)
  const float *h=inputs+4*896;
  u32 last=packs;
  q_pending=1;
  hal_q_stage_down(h,2);
  q_error=0;
  hal_q_stage_down((const float *)0,1);
  hal_q_stage_down(h,0);
  hal_q_stage_down(h,3);
  q_pending=0;
  hal_q_stage_down(h,2);
  VERIFY(packs==last);
  // A missed window, changed width, source, or shape must force a repack.
  const u32 testn=(QWEN_ROW&1)?1:2;
  if((r=trial(h,3-testn,768,4864,1,1)))return r;
  if((r=trial(h,testn,768,4864,1,1)))return r;
  if((r=trial(h+4864,testn,768,4864,1,1)))return r;
  if((r=trial(h+4864,testn,4608,896,1,1)))return r;
  if((r=trial(h+4864,testn,4608,896,0,1)))return r;
  VERIFY(packs==last+4+(QWEN_ROW==3) && overlap==48*(1+(QWEN_ROW==3)));
#ifdef QWEN_SPILL
  return test_spill(w,inputs+4*896);
#endif
#endif
  return 0;
}
