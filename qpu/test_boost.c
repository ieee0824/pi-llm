// Host checks for the Pi's policy. There is no mailbox or clock change here.
#include <assert.h>
#include <stdint.h>
typedef uint32_t u32;
static u32 now, clock_timeout, min_hz, max_hz, arm, reads, raises, restores;
static int fail_up, fail_down, fail_read;
#define NOW now
static void delay(u32 us) { now += us; }
static void show_value(const char *label, u32 v) { (void)label; (void)v; }

static u32 clock_property(u32 tag, u32 id) {
  if (tag == 0x30007 && id == 3) return min_hz;
  if (tag == 0x30004 && id == 3) return max_hz;
  assert(tag == 0x30047 && id >= 3 && id <= 5);
  reads++;
  if (fail_read) return ~0u;
  if (id == 3) return arm;
  return arm == max_hz ? (id == 4 ? 400000000 : 300000000) : 250000000;
}

static u32 clock_request(u32 tag, u32 id, u32 hz, u32 restore) {
  assert(tag == 0x38002 && id == 3);
  if (restore) {
    assert(hz == min_hz);
    restores++;
    if (fail_down > 0) { fail_down--; return ~0u; }
  } else {
    assert(hz == max_hz);
    raises++;
    if (fail_up) { arm = hz; clock_timeout = 1; return ~0u; }
  }
  return arm = hz;
}

#include "boost.h"

int main(void) {
  boost_begin();
  boost_end();
  assert(boost.error == BoostUnsupported && !raises && !restores);
  arm = min_hz = ArmIdle;
  max_hz = ArmRun + 1;
  boost_begin();
  boost_end();
  assert(boost.error == BoostUnsupported && !raises && !restores);

  max_hz = ArmRun;
  now = ~0u - 50; // Check timer wrap and an immediate cancellation.
  boost_begin();
  assert(arm == ArmRun && boost_pending && boost.up_us == 500);
  boost_end();
  boost_end();
  assert(arm == ArmIdle && !boost_pending && !boost.error);
  assert(raises == 1 && restores == 1 && reads == 6 && boost.down_us == 500);
  assert(boost.first.core == 400000000 && boost.last.v3d == 300000000);
  boost_report();

  fail_up = 1;
  boost_begin();
  boost_end();
  assert(boost.error == BoostRaiseFailed && restores == 2 && arm == ArmIdle);
  boost_begin();
  assert(boost.error == BoostUnsupported && raises == 2);
  clock_timeout = fail_up = 0;
  fail_down = fail_read = 1;
  boost_begin();
  boost_end();
  assert(boost.error == BoostReadFailed && restores == 4 && arm == ArmIdle);
  fail_read = 0;
  fail_down = 2;
  boost_begin();
  boost_end();
  assert(boost.error == BoostRestoreFailed && restores == 6);
  boost_begin();
  assert(raises == 4 && boost.error == BoostRestoreFailed);
  return 0;
}
