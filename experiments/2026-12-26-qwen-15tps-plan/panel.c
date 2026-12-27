// The arithmetic oracle is the original checked product from accel.rs.
// Check each row in both layouts before reusing either result bank.
#include "captured.h"
#define VERIFY(x) do { if (!(x)) return __LINE__; } while (0)
enum { F=4864, HEAD=3072, REST=1536, MAIN=4608 };
static float QALIGN QSCRATCH guarded[2*F+16],reference[2*F];
extern u32 qw_mul_checked(const float *,float *,u32);
static u32 bits(float x){u32 v;__builtin_memcpy(&v,&x,4);return v;}
static u32 fpscr(void){u32 v;__asm__ volatile("vmrs %0,fpscr":"=r"(v));return v;}
static void reset(void){
  q_bank=2;
  q_pending=1;
  q_error=q_cascade_source=0;
  q_previous_input_type=q_row_type(2,896);
}
u32 test_dispatch(void) {
  const float *input=(const float *)0x08000000;
  float *g=guarded+8,*a=q_result,*b=q_result+QBankSize;
  q_initialized=1;
  for(u32 l=0;l<24;l++) {
    const u32 pitch=2*(896*2+F);
    const float *x=input+l*pitch+4*896,*u=input+((l+7)%24)*pitch+4*896;
    reset();
    for(u32 i=0;i<2*F;i++)g[i]=reference[i]=x[i];
    for(u32 i=0;i<8;i++)guarded[i]=guarded[8+2*F+i]=-14;
    for(u32 i=0;i<2*F;i++)q_input[i]=-23;
    for(u32 i=2*F;i<QRowOffset+2*924;i++)q_input[i]=-19;
    for(u32 i=0;i<2*HEAD;i++)a[i]=u[i];
    for(u32 i=0;i<2*REST;i++)b[i]=u[2*HEAD+i];
    a[2*HEAD]=b[2*REST]=-11;
    for(u32 i=0;i<2;i++){
      VERIFY(!qw_mul_checked(a+i*HEAD,reference+i*F,HEAD));
      VERIFY(!qw_mul_checked(b+i*REST,reference+i*F+HEAD,REST));
    }
    u32 state=fpscr();
    VERIFY(!hal_q_cascade_panel(g,a,0));
    VERIFY(q_cascade_source==(u32)g && q_previous_input_type==q_row_type(2,896));
    VERIFY(fpscr()==state);
    for(u32 i=0;i<2*F;i++){
      u32 j=i%F;
      VERIFY(bits(g[i])==bits(j<HEAD?reference[i]:x[i]));
      VERIFY(bits(q_input[2*j+i/F])==bits(j<HEAD?reference[i]:-23.0f));
    }
    q_pending=0;
    VERIFY(!hal_q_cascade_panel(g,b,1));
    VERIFY(fpscr()==state && !q_cascade_source && !q_previous_input_type);
    VERIFY(q_raw_n==2 && q_raw_k==F && q_raw_stride==F && q_row_source==(u32)g);
    for(u32 i=0;i<2*F;i++){
      VERIFY(bits(g[i])==bits(reference[i]));
      VERIFY(bits(q_input[2*(i%F)+i/F])==bits(reference[i]));
    }
    for(u32 i=0;i<8;i++)VERIFY(guarded[i]==-14 && guarded[8+2*F+i]==-14);
    for(u32 i=0;i<2*HEAD;i++)VERIFY(bits(a[i])==bits(u[i]));
    for(u32 i=0;i<2*REST;i++)VERIFY(bits(b[i])==bits(u[2*HEAD+i]));
    VERIFY(a[2*HEAD]==-11 && b[2*REST]==-11);
    for(u32 i=2*F;i<QRowOffset+2*924;i++)VERIFY(q_input[i]==-19);
  }
  reset();
  VERIFY(hal_q_cascade_panel(g,b,1)==12);
  VERIFY(hal_q_cascade_panel(g,a,2)==12);
  VERIFY(hal_q_cascade_panel(g,b,0)==12);
  VERIFY(hal_q_cascade_panel(g,a+1,0)==12);
  VERIFY(hal_q_cascade_panel(0,a,0)==12);
  q_error=14;
  VERIFY(hal_q_cascade_panel(g,a,0)==12);
  reset();
  q_bank=1;
  VERIFY(hal_q_cascade_panel(g,a,0)==12);
  reset();
  q_previous_input_type=0;
  VERIFY(hal_q_cascade_panel(g,a,0)==12);
  for(u32 last=0;last<2;last++){
    float *src=last?b:a;
    u32 k=last?REST:HEAD;
    for(u32 pos=0;pos<2*k;pos++){
      if((pos%256)>7 && (pos%256)<248)continue;
      u32 value=pos%3==0?0x7fc00001:(pos%3==1?0xff800000:0x7f800000);
      float save=src[pos];
      __builtin_memcpy(&src[pos],&value,4);
      reset();
      if(last){ q_cascade_source=(u32)g; q_pending=0; }
      u32 state=fpscr();
      VERIFY(hal_q_cascade_panel(g,src,last)==14);
      VERIFY(fpscr()==state && q_previous_input_type==q_row_type(2,896) && !q_cascade_source);
      src[pos]=save;
    }
  }
  return 0;
}
