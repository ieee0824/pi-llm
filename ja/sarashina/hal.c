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
#ifdef SARA_DEV
static int warm;
static u32 warm_crc;
void hal_dev_entry(u32 marker, u32 inverse, u32 crc, u32 check) {
  warm = 0;
  if (inverse == ~marker && check == ~crc) {
    if (marker == 0x504c4431) warm = 1;
#ifdef SARA_PREPACK
    if (marker == 0x504c4432) warm = 2;
#endif
  }
  warm_crc = warm ? crc : 0;
}
int hal_dev_warm(void) { return warm; }
u32 hal_dev_crc(void) { return warm_crc; }
#ifdef SARA_PITCH
// Get ARM memory (base, length), not the installed SDRAM size. The
// mailbox helper rejects anything but a single range starting at zero.
u32 hal_arm_bytes(void) {
  u32 len = clock_property(0x10005, 0);
  return (len >= (384u << 20) && len <= (512u << 20) && !(len & 0xfffff)) ? len : 0;
}
#endif
#if defined(SARA_PREPACK) || defined(QWEN_FACTORS)
extern volatile u32 sara_upper_descriptors[60];
// No descriptors are installed unless the whole range belongs to ARM.
// Keep the top 4 MiB and everything owned by VideoCore unmapped.
int hal_map_weights(u32 bytes) {
  if (!bytes || bytes > (60u << 20)) return 0;
  u32 count = (bytes + 0xfffff) >> 20;
  if (hal_arm_bytes() < ((384 + count + 4) << 20)) return 0;
  volatile u32 *p = sara_upper_descriptors;
  for (u32 i = 0; i < count; i++)
    if (p[i] != 0) return 0;
  for (u32 i = 0; i < count; i++)
    p[i] = ((384 + i) << 20) | 0x141e; // section, WBWA, privileged RW, XN
  clean(p, count * 4);
  drain();
  __asm__ volatile("mcr p15,0,%0,c8,c7,0\n"
                   "mcr p15,0,%0,c7,c10,4\n"
                   "mcr p15,0,%0,c7,c5,4" :: "r"(0) : "memory");
  return 1;
}
#endif
int hal_dev_idle(void) {
  // A GPU timeout can clear q_pending without setting a fault register.
  return !q_pending && !q_fault && q_error != 10 &&
#ifdef SARA_EP0
    !ep0_busy() &&
#else
    !remaining && !line_pending &&
#endif
    (!configured || !((U(IN1) | U(IN0)) & BIT(31)));
}
void hal_prepare(void) { if (!warm) usb_prepare(); }
void hal_connect(void) {
  if (!warm) { usb_init(); return; }
  // A handoff is made only with idle IN endpoints. Keep device address,
  // endpoint data toggles and the already armed OUT1 across the jump.
  if (U(0x800) & 0x7f0u) {
    online = configured = usb_powered = 1;
    usb_attempts = 1;
    usb_started = NOW;
    usb_reached(5);
  }
}
#else
void hal_prepare(void) { usb_prepare(); }
void hal_connect(void) { usb_init(); }
#endif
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
