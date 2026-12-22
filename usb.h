// Full-speed CDC ACM, one packet at a time. DWC2 slave mode, no DMA/IRQs.
// BCM2835 register sequence adapted from FIDO2-sim's USB hardware layer.
typedef unsigned char byte;
typedef unsigned int u32;
#define BIT(n) (1u << (n))
#define U(r) (*(volatile u32 *)(0x20980000u + (r)))
#define NOW REG(0x20003004)
enum {
  IN0 = 0x900,
  IN1 = 0x920,
  IN2 = 0x940,
  OUT0 = 0xb00,
  OUT1 = 0xb20,
  ACTIVE = 1 << 15,
  NAK = 1 << 27,
  ACK = 1 << 26,
  STALL = 1 << 21,
  ONE = 1 << 19
};
static int online, configured, line_pending, command;
static byte setup[8], line[7] = {0, 0xc2, 1, 0, 0, 0, 8};
static const byte *tail;
static unsigned remaining;
static char transcript[8192];
static unsigned produced, sent;
static int streaming, ping;
#include "prompt.h"

static void delay(u32 us) {
  u32 start = NOW;
  while (NOW - start < us) {
  }
}
static int wait_reg(u32 reg, u32 mask, u32 expected) {
  u32 start = NOW;
  while ((U(reg) & mask) != expected)
    if (NOW - start > 100000)
      return 0;
  return 1;
}
static int power_usb(void) {
  static volatile u32 msg[8]
      __attribute__((aligned(32))) = {32, 0, 0x28001, 8, 0, 3, 3, 0};
  u32 addr = (u32)msg | 0x40000008, start = NOW;
  while (REG(0x2000b8b8) & BIT(31))
    if (NOW - start > 500000)
      return 0;
  __asm__ volatile("mcr p15,0,%0,c7,c10,4" ::"r"(0) : "memory");
  REG(0x2000b8a0) = addr;
  while (NOW - start < 1000000) {
    if (!(REG(0x2000b898) & BIT(30)) && REG(0x2000b880) == addr) {
      __asm__ volatile("mcr p15,0,%0,c7,c10,5" ::"r"(0) : "memory");
      return msg[1] == BIT(31) && msg[4] == (BIT(31) | 8) && (msg[6] & 3) == 1;
    }
  }
  return 0;
}
static void arm_rx(u32 ep, int is_setup) {
  U(ep + 16) = ONE | (is_setup ? BIT(29) | 8 : 64);
  U(ep) = (U(ep) & ~(STALL | NAK)) | ACTIVE | ACK | BIT(31);
}
static int flush(u32 flags) {
  U(0x10) = flags;
  if (!wait_reg(0x10, 0x30, 0))
    return 0;
  delay(1);
  return 1;
}
static int bus_reset(void) {
  receiving = streaming = ping = configured = line_pending = remaining =
      command = 0;
  U(0x800) &= ~0x7f0u;
  for (u32 ep = IN0; ep <= IN2; ep += 32) {
    U(ep) = NAK | ((ep != IN0 && (U(ep) & BIT(31))) ? BIT(30) : 0);
    U(ep + 8) = ~0u;
  }
  U(OUT0) = U(OUT1) = NAK;
  U(OUT0 + 8) = U(OUT1 + 8) = ~0u;
  if (!flush(0x420))
    return 0;
  U(0x81c) = 0x30007;
  U(0x810) = U(0x814) = 9;
  U(IN0) = ACTIVE;
  arm_rx(OUT0, 1);
  return 1;
}
static void usb_init(void) {
  if (!power_usb() || !wait_reg(0x10, BIT(31), BIT(31)))
    return;
  U(0xc) &= ~0x58u;
  U(0x10) = 1;
  if (!wait_reg(0x10, 1, 0))
    return;
  delay(100000);
  if (!wait_reg(0x10, BIT(31), BIT(31)))
    return;
  U(8) = 0;
  U(0xc) = (U(0xc) & ~(BIT(29) | 0x3f58)) | BIT(30) | (9 << 10) | 7;
  delay(25000);
  U(0xe00) = 0;
  delay(40000);
  if (!wait_reg(0x14, 1, 0))
    return;
  U(0x804) = 2;
  U(0x800) = BIT(18) | 1;
  U(0x18) = 0;
  U(0x24) = 512;
  U(0x28) = (64 << 16) | 512;
  U(0x104) = (64 << 16) | 576;
  U(0x108) = (32 << 16) | 640;
  if (!flush(16) || !bus_reset())
    return;
  U(0x804) |= BIT(11);
  delay(10);
  U(0x804) &= ~BIT(11);
  delay(3000);
  U(0x14) = ~0u;
  U(0x804) = 0x500;
  online = 1;
}
static int tx(u32 ep, const byte *p, unsigned n) {
  if ((U(ep) & (BIT(31) | STALL)) || (U(ep + 24) & 65535) < (n + 3) / 4)
    return 0;
  U(ep + 8) = ~0u;
  U(ep + 16) = ONE | n;
  U(ep) = (U(ep) & ~NAK) | ACK | BIT(31);
  for (unsigned i = 0; i < n; i += 4) {
    u32 word = 0;
    for (unsigned j = 0; j < 4 && i + j < n; j++)
      word |= (u32)p[i + j] << (8 * j);
    U(ep == IN0 ? 0x1000 : 0x2000) = word;
  }
  return 1;
}
// Local prototype VID/PID. One ACM function with interrupt IN and bulk IN/OUT.
static const byte device[] = {18,   1,    0,    2, 2, 0, 0, 64, 0xfe,
                              0xca, 0x11, 0x40, 0, 1, 0, 1, 2,  1};
static const byte config[] = {
    9, 2,    67, 0, 2, 1,    0,    0x80, 250, 9, 4,    0,    0, 1,
    2, 2,    1,  0, 5, 0x24, 0,    0x10, 1,   5, 0x24, 1,    0, 1,
    4, 0x24, 2,  2, 5, 0x24, 6,    0,    1,   7, 5,    0x82, 3, 16,
    0, 16,   9,  4, 1, 0,    2,    10,   0,   0, 0,    7,    5, 1,
    2, 64,   0,  0, 7, 5,    0x81, 2,    64,  0, 0};
static const byte lang[] = {4, 3, 9, 4},
                  product[] = {14, 3,   'P', 0,   'i', 0,   '-',
                               0,  'L', 0,   'L', 0,   'M', 0},
                  serial[] = {14, 3,   'P', 0,   'I', 0,   'L',
                              0,  'L', 0,   'M', 0,   '1', 0};
_Static_assert(sizeof config == 67, "configuration size");
static void stall(void) {
  U(IN0) |= STALL;
  U(OUT0) |= STALL;
}
static void control(void) {
  unsigned req = setup[0] * 256 + setup[1], val = setup[2] + 256 * setup[3],
           len = setup[6] + 256 * setup[7];
  byte status[2] = {0, 0};
  const byte *p = status;
  unsigned n = 0;
  remaining = line_pending = 0;
  U(IN0) &= ~STALL;
  if (req == 0x2120 && len == 7) {
    line_pending = 1;
    arm_rx(OUT0, 0);
    return;
  }
  arm_rx(OUT0, 1);
  switch (req) {
  case 0x8006:
    switch (val) {
    case 0x100:
      p = device;
      n = sizeof device;
      break;
    case 0x200:
      p = config;
      n = sizeof config;
      break;
    case 0x300:
      p = lang;
      n = sizeof lang;
      break;
    case 0x301:
      p = product;
      n = sizeof product;
      break;
    case 0x302:
      p = serial;
      n = sizeof serial;
      break;
    default:
      stall();
      return;
    }
    break;
  case 5:
    U(0x800) = (U(0x800) & ~0x7f0u) | ((val & 127) << 4);
    break;
  case 9:
    configured = val == 1;
    U(IN1) =
        NAK | BIT(22) | (configured ? ACTIVE | BIT(28) | (2 << 18) | 64 : 0);
    U(OUT1) = NAK | (configured ? ACTIVE | BIT(28) | (2 << 18) | 64 : 0);
    U(IN2) =
        NAK | BIT(23) | (configured ? ACTIVE | BIT(28) | (3 << 18) | 16 : 0);
    if (configured)
      arm_rx(OUT1, 0);
    break;
  case 0x8008:
    status[0] = configured;
    n = 1;
    break;
  case 0x8000:
  case 0x8100:
  case 0x8200:
    n = 2;
    break;
  case 0x810a:
    n = 1;
    break;
  case 0x010b:
    break;
  case 0x2122:
    if (!(val & 1))
      receiving = streaming = 0;
    break;
  case 0x2123:
    break;
  case 0xa121:
    p = line;
    n = 7;
    break;
  default:
    stall();
    return;
  }
  if (n > len)
    n = len;
  if (n > 64) {
    tail = config + 64;
    remaining = n - 64;
    n = 64;
  }
  if (!tx(IN0, p, n))
    stall();
}
static void usb_poll(void) {
  if (!online)
    return;
  for (int pass = 0; pass < 16; pass++) {
    u32 s = U(0x14);
    if (s & (BIT(12) | BIT(29))) {
      U(0x14) = s & (BIT(12) | BIT(29));
#if PIXEL_QPU
      upload_state = 0;
#endif
      online = bus_reset();
      return;
    }
    if (s & BIT(13)) {
      U(0x14) = BIT(13);
      U(0x804) |= 0x500;
    }
    if (!(s & 16))
      break;
    u32 r = U(0x20), ep = r & 15, n = (r >> 4) & 2047, type = (r >> 17) & 15;
    if (type == 6 || type == 2) {
      for (unsigned i = 0; i < n; i += 4) {
        u32 v = U(0x1000);
        for (unsigned j = i; j < n && j < i + 4; j++, v >>= 8) {
          byte c = v;
          if (type == 6 && !ep && n == 8)
            setup[j] = c;
          if (type == 2 && !ep && line_pending && n == 7)
            line[j] = c;
          if (type == 2 && ep == 1 && configured)
            receive_byte(c);
        }
      }
    } else if (type == 4 && !ep) {
      U(OUT0 + 8) = 0x8008;
      control();
    } else if (type == 3 && ep == 0) {
      U(OUT0 + 8) = 1;
      arm_rx(OUT0, 1);
      if (line_pending) {
        line_pending = 0;
        tx(IN0, 0, 0);
      }
    } else if (type == 3 && ep == 1 && configured) {
      U(OUT1 + 8) = 1;
      arm_rx(OUT1, 0);
    }
  }
  if (remaining && (U(IN0 + 8) & 1) && tx(IN0, tail, remaining))
    remaining = 0;
  // Short packets terminate host reads without a separate zero-length packet.
  // Do not occupy the bulk endpoint until the terminal requests data.
  if (configured && ping) {
#if PIXEL_W2 && PIXEL_QPU
    static const byte reply[] = "Pi-LLM ready prompt-v2 pixel-w2 stats-v1 len1024 qpu-v1 ram1\r\n";
#elif PIXEL_W2
    static const byte reply[] = "Pi-LLM ready prompt-v2 pixel-w2 stats-v1 len1024\r\n";
#elif PIXEL_QPU
    static const byte reply[] = "Pi-LLM ready prompt-v2 pixel-a stats-v1 len1024 qpu-v1 ram1\r\n";
#elif defined(PIXEL_A)
    static const byte reply[] = "Pi-LLM ready prompt-v2 pixel-a stats-v1 len1024\r\n";
#elif defined(KIN)
    static const byte reply[] = "Pi-LLM ready kin-v1 ja-wm4k seed42\r\n";
#elif defined(MERGED)
    static const byte reply[] = "Pi-LLM ready prompt-v2 ja-wm45 stats-v1\r\n";
#elif defined(HUNDRED)
    static const byte reply[] = "Pi-LLM ready prompt-v2 ja-wm100 stats-v1\r\n";
#elif defined(TEN)
    static const byte reply[] = "Pi-LLM ready prompt-v1 ja-wm10 stats-v1\r\n";
#elif defined(ARM_FAST)
    static const byte reply[] = "Pi-LLM ready prompt-v1 ja-wm bench-v1\r\n";
#elif defined(WHITEMATTER)
    static const byte reply[] = "Pi-LLM ready prompt-v1 ja-wm\r\n";
#elif defined(JAPANESE)
    static const byte reply[] = "Pi-LLM ready prompt-v1 ja-1M\r\n";
#else
    static const byte reply[] = "Pi-LLM ready prompt-v1\r\n";
#endif
    _Static_assert(sizeof reply - 1 < 64, "USB ping must fit one short packet");
    if (tx(IN1, reply, sizeof reply - 1))
      ping = 0;
  } else if (configured && streaming && sent < produced) {
    unsigned n = produced - sent;
    if (n > 63)
      n = 63;
    if (tx(IN1, (const byte *)transcript + sent, n))
      sent += n;
  }
}
