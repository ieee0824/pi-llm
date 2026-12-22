// Pi Zero W diagnostics. Only PIXEL_BOOST may issue an ARM rate request.
// Never write voltages, override thermal protection or clear sticky flags.
#if defined(WM4_COMPARE) || defined(SARASHINA_USB)
#include "mailbox.h"
#elif !PIXEL_QPU
#error "PIXEL_CLOCKS requires PIXEL_QPU or WM4_COMPARE"
#endif
static volatile u32 QALIGN clock_messages[1 + PIXEL_BOOST][16];
static u32 clock_timeout;

// One property per transaction. The firmware does not support duplicate
// tags in a message. A separate buffer for lowering the clock allows a
// best-effort restore even after a timed out read or boost request.
static u32 clock_request(u32 tag, u32 id, u32 hz, u32 restore) {
  if (clock_timeout & BIT(restore)) return ~0u;
  volatile u32 *msg = clock_messages[restore];
  u32 len = hz ? 12 : tag == 0x30046 ? 4 : 8;
  msg[0] = 24 + len;
  msg[1] = 0;
  msg[2] = tag;
  msg[3] = len;
  msg[4] = hz ? 12 : tag == 0x10005 ? 0 : 4; // Get ARM memory has an empty request.
  msg[5] = id;
  msg[6] = hz;
  msg[7] = msg[8] = 0; // Use the firmware's coupled turbo policy, then end tag.
  clean(msg, sizeof clock_messages[0]);
  drain();
  u32 start = NOW, req = bus(msg) | 8;
  while (REG(0x2000b8b8) & BIT(31)) {
    usb_poll();
    if (NOW - start > 100000) return ~0u;
  }
  REG(0x2000b8a0) = req;
  do {
    if (!(REG(0x2000b898) & BIT(30)) && REG(0x2000b880) == req) {
      discard(msg, sizeof clock_messages[0]);
      if (msg[1] != BIT(31) || msg[2] != tag ||
          (msg[4] != (BIT(31) | len) &&
           !(hz && msg[4] == (BIT(31) | 8)))) return ~0u;
      if (len == 4) return msg[5];
      return msg[5] == id ? msg[6] : ~0u;
    }
    usb_poll();
  } while (NOW - start < 100000);
  clock_timeout |= BIT(restore); // Never reuse an outstanding DMA buffer.
  return ~0u;
}

static u32 clock_property(u32 tag, u32 id) {
  return clock_request(tag, id, 0, 0);
}

static void show_value(const char *label, u32 value) {
  print(label);
  if (value == ~0u) print("na");
  else decimal(value);
}

#if PIXEL_BOOST
#include "boost.h"
#endif

static u32 read_ccnt(void) {
  u32 v;
  __asm__ volatile("mrc p15,0,%0,c15,c12,1" : "=r"(v) :: "memory");
  return v;
}

// ARM1176 PMU CCNT provides an independent cross-check. Only enable
// counting during this 2 ms probe, outside every measured generation.
static void show_clocks(void) {
  u32 hi, lo;
  do {
    hi = REG(0x20003008);
    lo = NOW;
  } while (hi != REG(0x20003008));
  u32 saved;
  __asm__ volatile("mrc p15,0,%0,c15,c12,0" : "=r"(saved) :: "memory");
  saved &= 0x0ffff879u; // no reset, write-one-to-clear or reserved bits
  __asm__ volatile("mcr p15,0,%0,c15,c12,0" :: "r"(1u) : "memory");
  u32 start = NOW, cycles = read_ccnt();
  while (NOW - start < 2000) {}
  cycles = read_ccnt() - cycles;
  u32 elapsed = NOW - start;
  __asm__ volatile("mcr p15,0,%0,c15,c12,0" :: "r"(saved) : "memory");
  u32 arm = clock_property(0x30047, 3);
  u32 core = clock_property(0x30047, 4);
  u32 v3d = clock_property(0x30047, 5);
  u32 dram = clock_property(0x30047, 8);
  u32 temp = clock_property(0x30006, 0);
  u32 flags = clock_property(0x30046, 0);
  show_value("\nclocks hi=", hi);
  show_value(" lo=", lo);
  show_value(" cycles=", cycles);
  show_value(" probe_us=", elapsed);
  show_value(" arm=", arm);
  show_value(" core=", core);
  show_value(" v3d=", v3d);
  show_value(" sdram=", dram);
  show_value(" temp_mc=", temp);
  show_value(" throttled=", flags);
  show_value(" timeout=", clock_timeout);
#if PIXEL_BOOST
  boost_report();
#endif
}
