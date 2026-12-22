// C ABI for the existing Pi Zero W hardware drivers. All request handling,
// FAT traversal, inference and timing live in Rust. Only SARA_RECORD
// exposes the single-sector write command to the tagged log implementation.
#define SARASHINA_USB 1
#define WM4 1 // power-before-cache and soft disconnect/retry path in usb.h
#define PIXEL_BOOST 1
#include "../../uart.h"
#include "../../usb.h"
static u32 sara_rca;
#include "../hundred/sd_pio.h"
static void print(const char *s) { (void)s; }
static void decimal(u32 n) { (void)n; }
#include "../../qpu/clocks.h"
#ifdef SARA_QPU
#include "qpu.h"
#endif

#ifdef SARA_RECORD
static u32 log_state;
void hal_log_state(u32 state) { log_state = state; }
int hal_log_sector(u32 lba, Sector *p) { return sd_sector(lba, p, 1); }
u32 hal_usb_stage(void) { return usb_stage; }
u32 hal_usb_power_tries(void) { return usb_power_tries; }
u32 hal_usb_attempts(void) { return usb_attempts; }
u32 hal_usb_powered(void) { return usb_powered; }
static void log_light(void) {
  u32 phase = NOW % 2000000u;
  // A stopped CPU can also leave the LED on. A continuous 5 Hz signal
  // can only be emitted by a running CPU after the final readback.
  int on = log_state == 1 ? phase % 1000000u < 500000u :
           (log_state == 2 || phase < 600000u) && phase % 200000u < 100000u;
  REG(on ? 0x2020002c : 0x20200020) = BIT(15);
}
#endif
void hal_prepare(void) { usb_prepare(); }
void hal_connect(void) { usb_init(); }
void hal_poll(void) {
#ifdef SARA_QPU
  q_poll();
#endif
  usb_poll();
#ifdef SARA_RECORD
  if (log_state) {
    log_light();
    return;
  }
#endif
  usb_recover();
}
int hal_configured(void) { return configured; }
int hal_tx(const byte *p, u32 len) {
  return configured && len <= 63 && tx(IN1, p, len);
}

int hal_sd_start(void) { sd_error = 0; return sd_init(); }
u32 hal_sd_rca(void) { return sara_rca; }
u32 hal_sd_error(void) { return sd_error; }
int hal_sd_command(u32 cmd, u32 arg, u32 flags) { return sd_command(cmd, arg, RESPONSE | flags); }
int hal_sd_interrupt(u32 mask) { return sd_interrupt(mask); }
int hal_sd_end(void) { return sdwait(0x24, 2, 0); }
int hal_sd_read(u32 lba, Sector *p) { return sd_sector(lba, p, 0); }

void hal_boost_begin(void) { boost_begin(); }
void hal_boost_end(void) { boost_end(); }
u32 hal_boost_error(void) { return boost.error; }
u32 hal_first_arm(void) { return boost.first.arm; }
u32 hal_last_arm(void) { return boost.last.arm; }
u32 hal_arm(void) { return clock_property(0x30047, 3); }
u32 hal_temp(void) { return clock_property(0x30006, 0); }
u32 hal_flags(void) { return clock_property(0x30046, 0); }
