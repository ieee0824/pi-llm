// Link the actual H24 shim against the same register-sized uniforms as
// firmware. Replace only publication and execution with a checked read.
typedef unsigned u32;
typedef unsigned char byte;
#define QWEN_READ 2
#define QWEN_ROW_WIDE
static u32 q_initialized=1,q_pending,q_error,q_uniforms[12][32];
static float q_result[192];
static u32 range, submitted;
static const u32 sweep_code[]={0};
static u32 q_shared(const void *p) {return (u32)p|0x40000000u;}
static u32 q_model_range(const byte *p,u32 n) {return (u32)p==range && n==2580480u;}
static void q_publish(void) {}
static void q_start(const u32 *code,u32 workers) {
    if (code==sweep_code && workers==12) ++submitted;
}
#include "sweep.h"

u32 *sweep_fixture(u32 i) {return i<12 && submitted ? q_uniforms[i] : 0;}
void sweep_begin(u32 p) {range=p;submitted=0;}
u32 sweep_dest(u32 i) {return q_shared(q_result+16*i);}
