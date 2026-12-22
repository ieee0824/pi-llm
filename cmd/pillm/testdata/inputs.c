// Replay the shapes checked by net::tests::input_tile_plan. The GPU cannot
// run in raspi0 QEMU. Instead check every bit it would read, including lanes
// that are discarded at the end of a short batch.
#include "uart.h"
typedef unsigned u32;
#include "ja/sarashina/qinput.h"

static float source[16*4480], packed[3][16*4096+1];
static u32 writes[3], hits[3], calls, errors, epoch;
static void hex(u32 n) {
  for (int i=28; i>=0; i-=4) send("0123456789abcdef"[(n >> i) & 15]);
}
static u32 bits(float x) {
  union {float f; u32 u;} v = {x};
  return v.u;
}
static void renew(u32 n, u32 stride) {
  // Intentionally reuse the same base address after every normalization.
  // Values are distinct across rows and epochs, with no rounding to test.
  ++epoch;
  for (u32 i=0;i<n*stride;++i)
    source[i] = (float)(epoch * 100000 + i);
}
static void tile(u32 n, u32 stride, u32 col, u32 k, u32 reuse_from) {
  const u32 width = n==1 ? 1 : q_use_quad(n) ? 4 : 2;
  const u32 rows = (n + width-1) & ~(width-1);
  const u32 words = rows*k;
  ++calls;
  for (u32 mode=0;mode<3;++mode) {
    const u32 reuse = mode >= reuse_from;
    float *out = packed[mode];
    out[words] = -1.f;
    const float *x = source + col;
    q_prepare_input(out, x, n, k, stride, n>1, width==4, reuse);
    hits[mode] += reuse;
    if (!reuse) writes[mode] += words;
    errors += out[words] != -1.f;
    for (u32 row=0;row<rows;++row) {
      u32 start = row & ~(width-1);
      u32 lane = row - start;
      u32 ref = (row<n ? row : n-1)*stride;
      for (u32 i=0;i<k;++i)
        errors += bits(out[start*k+i*width+lane]) != bits(x[ref+i]);
    }
  }
}
void generate(void) {
  init();
  for (u32 n=1;n<=16;++n) {
    epoch = calls = 0;
    for (u32 i=0;i<3;i++) writes[i]=hits[i]=0;
    for (u32 layer=0;layer<24;layer++) {
      renew(n,1280);
      tile(n,1280,0,1280,3); // Q
      tile(n,1280,0,1280,2); // K
      tile(n,1280,0,1280,2); // V
      renew(n,1280);
      tile(n,1280,0,1280,3); // O (same address, new input)
      renew(n,1280);
      tile(n,1280,0,1280,3); // gate rows 0..4096
      tile(n,1280,0,1280,1); // remaining gate rows
      tile(n,1280,0,1280,2); // up
      tile(n,1280,0,1280,1);
      renew(n,4480);
      tile(n,4480,0,4096,3); // down columns 0..4096
      tile(n,4480,4096,384,3);
    }
    renew(1,1280);
    for (u32 t=0;t<25;t++) tile(1,1280,0,1280,t ? 1 : 3);
    errors += calls != 265 || hits[0] || hits[1] != 72 || hits[2] != 144;
    hex(n);
    for (u32 i=0;i<3;i++) { send(' '); hex(writes[i]); }
    send(' '); hex(errors); send('\n');
  }
  send('E');send('N');send('D');send('\n');
  for (;;) __asm__ volatile("wfi");
}
