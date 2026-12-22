// Same ARM parser, model buffer and inference code as the SD image.
// No simulated QPU or physical USB. Hide only the hardware entry point.
#define generate boot_demo
#include "infer.c"
#undef generate
#include "build/pixel-a/frame.h"
_Static_assert(WM_BYTES == 3997996 && PIXEL_WEIGHT_CRC == 0xd9576d94u &&
               PIXEL_ALPHABET_CRC == 0x1ee4711eu, "expected New-42");

static void feed(const char *s) {
  while (*s) receive_byte(*s++);
}

static int reload(void) {
  static const char hex[] = "0123456789abcdef";
  const byte *data = (const byte *)&weights;
  feed("W1ee4711ed9576d94");
  for (unsigned i = 0; i < WM_BYTES; ++i) {
    receive_byte(hex[data[i] >> 4]);
    receive_byte(hex[data[i] & 15]);
  }
  receive_byte('\n');
  if (command != 'U' || !upload_valid) return 0;
  command = 0;
  if (!install_model() || upload_valid || upload_state) return 0;
  for (unsigned i = 0; i < WM_BYTES; ++i)
    if (data[i] != staging[i]) return 0;
  return 1;
}

void generate(void) {
  init();
  cache_on();
  qerror = 2;  // QEMU cannot run qinit. Hold this constant throughout.
  for (int run = 0; run < 10; ++run) {
    if (run == 7) {
      if (!reload()) { print("FAIL reload\n"); return; }
      print("reload ok d9576d94\n");
    }
    feed(":90018040");
    feed(frame + 1);
    if (command != 'c' || !custom_cpu || custom_output != 64 ||
        custom_len != 6 || qmask || qcalls) {
      print("FAIL frame\n");
      return;
    }
    command = 0;
    story(custom, custom_len);
  }
  print("simulation done\n");
}
