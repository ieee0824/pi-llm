// Bare-metal regression fixture. Run the normal slave-mode FIFO decoder on
// ARM. Only the DWC2 register bank, status queue and packet FIFO are scripted.
// PL011 is used for test output. No USB passthrough, model or SD is required.
#include "uart.h"
static volatile unsigned *test_usb_register(unsigned);
#define SARA_EP0_TEST 1
#define SARA_DEV 1
#define SARASHINA_USB 1
#define WM4 1
#include "usb.h"

static volatile u32 regs[0x2100 / 4], fifo[32], event_word, flags;
static unsigned pos, frames, errors, resets, bulk, stalls, disable, flushes;
static unsigned frozen;
#define R(offset) regs[(offset) / 4]
#ifdef SARA_EP0
// Preserve the order within each endpoint, but allow all interleavings of
// 16 bulk events and four control events. usb_poll drains at most 16 at once.
static struct {
  u32 word, a, b;
} queue[20];
static unsigned qpos, qlen, hold_status, checking, bulk_pos;
static void queue_pop(void) {
  event_word = queue[qpos].word;
  pos = 0;
  fifo[0] = queue[qpos].a;
  fifo[1] = queue[qpos].b;
  if (hold_status && event_word == (3u << 17))
    R(IN0) |= BIT(31);
  if (++qpos == qlen)
    flags = 0;
}
#endif
void sara_rx(byte b) {
#ifdef SARA_EP0
  if (checking && b != ++bulk_pos)
    ++errors;
#endif
  bulk += b;
}
void sara_reset(void) { ++resets; }

// Deliver either one event or the next event of a scripted batch.
// The completion bit is set explicitly by complete(). A transfer
// accepted by tx writes all ones to DIEPINT; count it once on return.
static volatile u32 *test_usb_register(unsigned r) {
  if (r == 0x14)
    return &flags;
  if (r == 0x20) {
#ifdef SARA_EP0
    if (qpos < qlen) {
      queue_pop();
      return &event_word;
    }
#endif
    flags = 0;
    return &event_word;
  }
  if (r == 0x1000)
    return &fifo[(pos++) & 31u];
  if (r == 0x10 && R(0x10)) {
    if (R(0x10) == BIT(5))
      ++flushes;
    R(0x10) = 0;
  }
  if (r == IN0 + 8 && !frozen && (R(IN0) & BIT(31))) {
    if (R(IN0) & NAK)
      R(IN0 + 8) |= BIT(6);
    if (R(IN0) & BIT(30)) {
      R(IN0) &= ~(BIT(31) | BIT(30) | NAK);
      R(IN0 + 8) |= BIT(1);
      ++disable;
    }
  }
  return &R(r);
}
static void poll_once(void) {
  usb_poll();
  if (R(IN0 + 8) == ~0u) {
    ++frames;
    R(IN0 + 8) = 0;
  }
  if (R(IN0) & STALL)
    ++stalls;
}
static void event(unsigned type, unsigned ep, unsigned n, u32 a, u32 b) {
  pos = 0;
  fifo[0] = a;
  fifo[1] = b;
  event_word = (type << 17) | (n << 4) | ep;
  flags = BIT(4);
  poll_once();
}
static void complete(void) {
  R(IN0) = ACTIVE;
  R(IN0 + 8) = 1;
}
static void reset(void) {
  R(IN0 + 24) = 64;
  R(IN1 + 24) = 64;
  flags = 0;
  online = 1;
  if (!bus_reset())
    ++errors;
  configured = 1;
  complete();
  frames = stalls = bulk = 0;
}
static void request(unsigned code, unsigned value, unsigned len) {
  event(6, 0, 8, (value << 16) | ((code & 255) << 8) | (code >> 8), len << 16);
  event(4, 0, 0, 0, 0);
}
static void out(unsigned n, unsigned value) {
  event(2, 0, n, value, 0x80000);
}
static void out_done(void) { event(3, 0, 0, 0, 0); }
static int ack(unsigned n) {
  return frames == 1 && R(IN0 + 16) == (ONE | n) &&
         (R(IN0) & BIT(31)) && !(R(IN0) & STALL);
}
static void check(int ok, const char *name) {
  if (ok)
    return;
  ++errors;
  send('!');
  while (*name)
    send(*name++);
  send('\n');
}
static void print(const char *s) {
  while (*s)
    send(*s++);
}
static void number(unsigned n) {
  unsigned div = 1000;
  int leading = 1;
  for (;;) {
    unsigned digit = 0;
    while (n >= div) {
      n -= div;
      ++digit;
    }
    if (digit || !leading || div == 1) {
      send('0' + digit);
      leading = 0;
    }
    if (div == 1)
      return;
    div = div == 1000 ? 100 : (div == 100 ? 10 : 1);
  }
}

static int line_trial(unsigned delay_polls, unsigned value) {
  reset();
  request(0x2120, 0, 7);
  out(7, value);
  if (frames || stalls)
    return 0;
  if (delay_polls)
    R(IN0) |= BIT(31);
  out_done();
  if (delay_polls) {
    for (unsigned i = 1; i < delay_polls; ++i)
      poll_once();
    if (frames || stalls)
      return 0;
    complete();
    poll_once();
  }
  if (!ack(0) || stalls)
    return 0;
  complete();
  for (unsigned i = 0; i < 4; ++i)
    poll_once();
  return frames == 1 && !stalls;
}

static void normal(void) {
  reset();
  request(0x2120, 0, 7);
  out(7, 115200);
  out_done();
  check(ack(0), "SET_LINE_CODING");
  complete();
  frames = 0;
  request(0xa121, 0, 7);
  check(ack(7) && fifo[0] == 115200 && fifo[1] == 0x80000, "GET_LINE_CODING");
  complete();
  frames = 0;
  request(0x8006, 0x200, 67);
  check(ack(64) && fifo[0] == 0x00430209, "descriptor first packet");
  complete();
  poll_once();
  check(frames == 2 && R(IN0 + 16) == (ONE | 3) && !remaining,
        "descriptor last packet");
  complete();
  frames = 0;
  unsigned r = resets;
  request(0x2122, 0, 0);
  check(ack(0) && resets == r + 1, "DTR");
  complete();
  frames = 0;
  request(0x21fe, 0, 0);
  check((R(IN0) & STALL) && !frames, "unsupported");
  request(0x2122, 1, 0);
  check(ack(0) && resets == r + 1, "stall cleared by next setup");
}

#ifdef SARA_EP0
static void mixed(unsigned a, unsigned b, unsigned c, unsigned d,
                  unsigned mode, unsigned value) {
  reset();
  unsigned packet = 0;
  for (unsigned i = 0; i < 20; ++i) {
    queue[i].a = queue[i].b = 0;
    if (i == a) {
      queue[i].word = (6u << 17) | (8 << 4);
      queue[i].a = 0x2021;
      queue[i].b = 7 << 16;
    } else if (i == b) {
      queue[i].word = 4u << 17;
    } else if (i == c) {
      queue[i].word = (2u << 17) | (7 << 4);
      queue[i].a = value;
      queue[i].b = 0x80000;
    } else if (i == d) {
      queue[i].word = 3u << 17;
    } else {
      if (packet & 1) {
        queue[i].word = (3u << 17) | 1;
      } else {
        queue[i].word = (2u << 17) | (4 << 4) | 1;
        queue[i].a = 0x04030201 + (packet >> 1) * 0x04040404u;
      }
      ++packet;
    }
  }
  qpos = bulk_pos = 0;
  qlen = 20;
  checking = 1;
  hold_status = mode != 0;
  flags = BIT(4);
  poll_once();
  check(qpos == 16 && flags == BIT(4), "drain boundary");
  if (a < 16 && d >= 16)
    check(ep0_busy() && !frames, "busy across boundary");
  poll_once();
  checking = hold_status = 0;
  check(qpos == 20 && !flags && bulk_pos == 32 && bulk == 528 && !stalls,
        "mixed OUT and data");
  check(line[0] == (byte)value && line[1] == (byte)(value >> 8) &&
        line[2] == (byte)(value >> 16) && line[3] == (byte)(value >> 24) &&
        !line[4] && !line[5] && line[6] == 8, "mixed coding");
  if (mode) {
    poll_once();
    poll_once();
    check(!frames && ep0_busy(), "pending status");
  }
  if (mode == 3) {
    // A bus reset also writes all-ones to the interrupt status register.
    flags = BIT(12);
    usb_poll();
    flags = 0;
    complete();
    poll_once();
    check(!frames && !configured && !ep0_busy(), "reset pending status");
    return;
  }
  if (mode == 1) {
    complete();
    poll_once();
  }
  if (mode != 2) {
    check(ack(0) && !ep0_busy(), "mixed ack");
    complete();
    poll_once();
    check(frames == 1, "mixed duplicate");
    frames = 0;
  } else {
    complete(); // let the new SETUP preempt the queued status
  }
  request(0xa121, 0, 7);
  check(ack(7) && fifo[0] == value && fifo[1] == 0x80000 && !ep0_busy(),
        "mixed GET_LINE_CODING");
  complete();
  poll_once();
  check(!stalls && frames == 1, "foreign completion");
}

static void interleavings(void) {
  print("FIFO");
  for (unsigned mode = 0; mode < 4; ++mode) {
    unsigned count = 0;
    for (unsigned a = 0; a < 17; ++a)
      for (unsigned b = a + 1; b < 18; ++b)
        for (unsigned c = b + 1; c < 19; ++c)
          for (unsigned d = c + 1; d < 20; ++d) {
            mixed(a, b, c, d, mode, 115200 + count);
            if (errors)
              return;
            ++count;
          }
    check(count == 4845, "combination count");
    print(" ");
    number(count);
  }
  print("\n");
}

static void regressions(void) {
  reset();
  request(0x2120, 0, 7);
  out(6, 9600);
  out_done();
  check(!frames && stalls, "short line coding");
  request(0xa121, 0, 7);
  check(ack(7) && fifo[0] == 115200, "preserve line coding");
  reset();
  request(0x2120, 0, 7);
  out_done();
  check(!frames && stalls, "missing line coding");
  reset();
  request(0x2120, 0, 7);
  out(7, 4800);
  out(7, 9600);
  out_done();
  check(!frames && stalls, "duplicate line coding");

  // Busy TX FIFO, not a protocol error. Delayed status must outlive control().
  reset();
  R(IN0 + 24) = 0;
  request(0x8008, 0, 1);
  event(2, 1, 2, 0x0201, 0);
  event(3, 1, 0, 0, 0);
  check(!frames && !stalls && bulk == 3 && (R(OUT1) & BIT(31)),
        "bulk while control blocked");
  R(IN0 + 24) = 64;
  pos = 0;
  poll_once();
  check(ack(1) && fifo[0] == 1, "delayed GET_CONFIGURATION");

  // A new SETUP cancels both a deferred first packet and any descriptor tail.
  reset();
  R(IN0 + 24) = 0;
  request(0x8006, 0x200, 67);
  check(!frames && !stalls, "descriptor blocked");
  R(IN0 + 24) = 64;
  request(0x2122, 1, 0);
  check(ack(0), "supersede descriptor");
  complete();
  poll_once();
  check(frames == 1 && !remaining, "no stale tail");

  reset();
  R(IN0 + 24) = 0;
  request(0x8006, 0x200, 67);
  R(IN0 + 24) = 64;
  pos = 0;
  poll_once();
  check(ack(64) && fifo[0] == 0x00430209, "delayed descriptor");
  complete();
  poll_once();
  check(frames == 2 && R(IN0 + 16) == (ONE | 3), "delayed descriptor tail");

  reset();
  request(0x2120, 0, 7);
  out(7, 57600);
  R(IN0) |= BIT(31);
  out_done();
  complete();
  request(0x8008, 0, 1);
  check(ack(1) && fifo[0] == 1, "supersede deferred ZLP");

  reset();
  R(IN0 + 24) = 0;
  request(0x8008, 0, 1);
  flags = BIT(12);
  usb_poll();
  flags = 0;
  complete();
  R(IN0 + 24) = 64;
  poll_once();
  check(!configured && !frames && !stalls, "cancel on bus reset");

  reset();
  request(0x8006, 0x200, 67);
  frames = 0;
  unsigned d = disable, f = flushes;
  request(0x2122, 1, 0);
  check(ack(0) && disable == d + 1 && flushes == f + 1 && !remaining,
        "abort still-enabled previous IN0");

  // The normal path must not spin forever even if the register never changes.
  reset();
  frozen = 1;
  R(IN0) |= BIT(31);
  request(0x2122, 1, 0);
  check(!frames, "stuck controller");
  frozen = 0;
  complete();
  request(0x8008, 0, 1);
  check(ack(1), "fresh request after stuck controller");
}
#endif

void generate(void) {
  init();
  print("ARM EP0");
  static const unsigned delays[] = {0, 1, 2, 16, 255};
  for (unsigned i = 0; i < 5; ++i) {
    unsigned count = 0;
    for (unsigned j = 0; j < 64; ++j)
      count += line_trial(delays[i], 115200 + j);
    print(" ");
    number(delays[i]);
    print("=");
    number(count);
  }
  print("\n");
  normal();
  check(disable == 0 && flushes == 0, "no abort on ordinary transfers");
#ifdef SARA_EP0
  regressions();
  interleavings();
#endif
  print("errors=");
  number(errors);
  print("\nEND EP0\n");
  for (;;)
    __asm__ volatile("wfi");
}
