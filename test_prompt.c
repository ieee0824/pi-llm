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
