// Exercise the same byte parser and inference on ARM without a USB host.
#define generate boot_demo
#include "infer.c"
#undef generate
#ifdef PIXEL_SEQUENCE
#include "build/pixel-a/sequence.h"
#elif defined(PIXEL_A)
#include "build/pixel-a/frame.h"
#elif defined(MERGED)
#include "build/merged/frame.h"
#elif defined(HUNDRED)
#include "build/hundred/frame.h"
#elif defined(TEN)
#include "build/ten/frame.h"
#elif defined(WHITEMATTER)
#include "build/wm/frame.h"
#elif defined(JAPANESE)
#include "build/ja/frame.h"
#else
#include "build/frame.h"
#endif

static void feed(const char *s) {
  while (*s)
    receive_byte(*s++);
}
void generate(void) {
  init();
#ifdef ARM_FAST
  cache_on();
#endif
  feed(":ffff\n:000\n:003r!\n:00\n:");
  for (int i = 0; i < 128; ++i)
#if defined(HUNDRED) || defined(PIXEL_A)
    feed("0003");
#else
    feed("003");
#endif
  feed("\n");
#ifdef PIXEL_A
  // Malformed, duplicate and missing lengths must not start a request.
  feed(":80000003\n:84010003\n:800180010003\n:8100\n");
#if PIXEL_QPU
  feed(":900190010003\n:800190010003\n");
  if (command) return;
  feed(":900180010003\n");
  if (command != 'c' || !custom_cpu || custom_output != 1) return;
  command = custom_len = 0;
  feed("W0000000000000000ff\n");
  if (command != 'U' || upload_valid) return;
  command = 0;
  // Round-trip the full SD image through the wire parser, then verify
  // a deliberately different first byte is restored on successful commit.
  static const char hex[] = "0123456789abcdef";
  feed("W");
  for (int i=28;i>=0;i-=4) receive_byte(hex[(PIXEL_ALPHABET_CRC >> i)&15]);
  for (int i=28;i>=0;i-=4) receive_byte(hex[(PIXEL_WEIGHT_CRC >> i)&15]);
  byte *raw = (byte *)&weights;
  for (unsigned i=0;i<sizeof weights;i++) {
    receive_byte(hex[raw[i]>>4]);
    receive_byte(hex[raw[i]&15]);
  }
  receive_byte('\n');
  if (command != 'U' || !upload_valid) return;
  command = 0;
  byte saved = raw[0];
  raw[0] ^= 1;
  qerror = 2; // QEMU does not execute QPU code.
  if (!install_model() || raw[0] != saved) return;
#endif
#endif
  if (command || ping || custom_len)
    return;
#ifdef PIXEL_SEQUENCE
  for (unsigned i = 0; i < sizeof frames / sizeof *frames; ++i) {
    feed(frames[i]);
    if (command != 'c') return;
    command = 0;
    story(custom, custom_len);
  }
#else
  feed(frame);
  if (command != 'c')
    return;
  command = 0;
  story(custom, custom_len);
#endif
}
