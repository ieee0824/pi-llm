// Keep the real queue submission and capture the last register stores
// before the QPU fetches a program. Do not test the two selectors in isolation.
#include "captured.h"
#define VERIFY(c) do { if (!(c)) return __LINE__; } while (0)
static volatile u32 uniform[12],pc[12],other_mmio;
static u32 issued,armed,bad;

static volatile u32 *entry_reg(u32 off) {
  if (off==0x434 && !armed && issued<12) {
    armed=1;
    return uniform+issued;
  }
  if (off==0x430 && armed && issued<12) {
    armed=0;
    return pc+issued++;
  }
  if (off==0x434 || off==0x430) bad=1;
  return &other_mmio;
}

static u32 launch(const u32 *program,const u32 *first8,u32 workers) {
  issued=armed=bad=0;
  q_pending=0;
  q_start(program,workers);
  VERIFY(!armed && !bad && issued==workers && q_pending==workers);
  for (u32 i=0;i<workers;i++) {
    u32 index=i;
#if QW_ORDER==1
    index=(i% (workers/4))*4+i/(workers/4);
#endif
    VERIFY(uniform[i]==q_shared(q_uniforms[index]));
    VERIFY(pc[i]==q_shared(index<8?first8:program));
  }
  return 0;
}

#if defined(TRACE_SOLO) || defined(TRACE_PAIR)
// Exercise the descriptor builders and the RAM-backed register writer
// together. The original test supplies the QPU's output and fault cases.
#define test_dispatch exercise_builders
#if defined(TRACE_SOLO)
#include "solo.c"
#else
#include "prefix.c"
#endif
#undef test_dispatch
static u32 failure, checked;
static void checked_launch(const u32 *program,u32 workers) {
  const u32 *first8=program;
  if(program==q_first_down) first8=q_code4;
  if(program==q_start_down) first8=q_cross2;
  if(q_pending && !failure) failure=__LINE__;
  prefix_capture(program,workers);
  const u32 e=launch(program,first8,workers);
  if(e && !failure) failure=e;
  checked+=workers;
  workers_seen=workers;
  sent=program;
  starts++;
}

u32 test_dispatch(void) {
  const u32 e=exercise_builders();
  if(e) return e;
  VERIFY(starts>=24*2 && checked>=24*24);
  return failure;
}
#else
u32 test_dispatch(void) {
  const u32 *programs[]={q_first_down,q_last_down,q_start_down,q_resume_down,
                         q_plane1,q_plane2,q_code4,q_cross2};
  const u32 *first[]={q_code4,q_last_down,q_cross2,q_resume_down,
                      q_plane1,q_plane2,q_code4,q_cross2};
  for (u32 j=0;j<8;j++) {
    u32 e=launch(programs[j],first[j],j<6?12:8);
    if(e) return e;
  }
  return 0;
}
#endif
