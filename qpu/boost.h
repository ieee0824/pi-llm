// Pi Zero W only. The firmware owns voltage, GPU coupling and throttling.
// No rate is taken from the USB frame. A failed probe must not stop inference.
enum {
  ArmIdle = 700000000u, ArmRun = 1000000000u,
  BoostUnsupported = 1, BoostRaiseFailed = 2, BoostRestoreFailed = 4,
  BoostReadFailed = 8
};
struct boost_rates { u32 arm, core, v3d; };
static struct {
  u32 error, up_us, down_us;
  struct boost_rates first, last;
} boost;
static int boost_pending, boost_disabled;

static struct boost_rates boost_measure(void) {
  struct boost_rates r;
  r.arm  = clock_property(0x30047, 3);
  r.core = clock_property(0x30047, 4);
  r.v3d  = clock_property(0x30047, 5);
  if (!r.arm || !r.core || !r.v3d ||
      r.arm == ~0u || r.core == ~0u || r.v3d == ~0u)
    boost.error |= BoostReadFailed;
  return r;
}

static void boost_restore(void) {
  if (!boost_pending) return;
  // One retry on a rejected reply. clock_request refuses to reuse the
  // restore buffer if the previous request might still be in flight.
  if (clock_request(0x38002, 3, ArmIdle, 1) != ArmIdle &&
      clock_request(0x38002, 3, ArmIdle, 1) != ArmIdle) {
    boost.error |= BoostRestoreFailed;
    boost_disabled = 1;
  }
  boost_pending = 0;
  delay(500);
}

static void boost_begin(void) {
  u32 start = NOW;
  boost.up_us = boost.down_us = 0;
  boost.first.arm = boost.first.core = boost.first.v3d = ~0u;
  boost.last = boost.first;
  if (boost_disabled) return; // Keep the failure visible until reboot.
  boost.error = 0;
  if (clock_timeout || clock_property(0x30007, 3) != ArmIdle ||
      clock_property(0x30004, 3) != ArmRun) {
    boost.error = BoostUnsupported;
    return;
  }
  // A missing acknowledgment does not mean the change was not applied.
  boost_pending = 1;
  if (clock_request(0x38002, 3, ArmRun, 0) != ArmRun) {
    boost.error |= BoostRaiseFailed;
    boost_restore();
  } else {
    delay(500);
    boost.first = boost_measure();
  }
  boost.up_us = NOW - start;
}

static void boost_end(void) {
  if (!boost_pending) return;
  u32 start = NOW;
  boost.last = boost_measure();
  boost_restore();
  boost.down_us = NOW - start;
}

static void boost_report(void) {
  show_value(" boost_error=", boost.error);
  show_value(" up_us=", boost.up_us);
  show_value(" down_us=", boost.down_us);
  show_value(" run_arm=", boost.first.arm);
  show_value(" run_core=", boost.first.core);
  show_value(" run_v3d=", boost.first.v3d);
  show_value(" end_arm=", boost.last.arm);
  show_value(" end_core=", boost.last.core);
  show_value(" end_v3d=", boost.last.v3d);
}
