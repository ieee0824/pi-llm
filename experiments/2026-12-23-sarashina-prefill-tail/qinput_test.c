// Run with address and undefined-behavior sanitizers on the host.
#include <assert.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
typedef uint32_t u32;
#include "../../ja/sarashina/qinput.h"

static void check_shape(u32 n, u32 k, u32 stride) {
  const u32 len = (n-1)*stride + k;
  const u32 padded = (n+3)/4*4;
  float *x = malloc(len * sizeof(float));
  float *out = malloc(padded*k * sizeof(float));
  assert(x && out && padded <= 16);
  for (u32 i=0; i<len; i++) x[i] = (float)(i+1);
  for (u32 i=0; i<padded*k; i++) out[i] = -1.f;
  q_interleave4(out, x, n, k, stride);
  for (u32 a=0; a<padded; a++) for (u32 i=0; i<k; i++) {
    u32 off = (a/4)*4*k + 4*i + a%4;
    assert(out[off] == x[(a<n ? a : n-1)*stride + i]);
  }
  free(out);
  free(x);
}

int main(void) {
  for (u32 n=1; n<=16; n++) {
    const u32 quad = n>=SARA_QUAD_MIN || (n>1 && (n%4==3 || n%4==0));
    assert(q_use_quad(n) == quad);
    const u32 width = n==1 ? 1 : quad ? 4 : 2;
    const u32 rounded = ((n+width-1)/width)*width;
    assert(n<=rounded && rounded<=16 && rounded-n<width);
    for (u32 m=128; m<=4096; m+=128) {
      assert(rounded*m<=16*4096 && (n-1)*m+m<=rounded*m);
    }
    // The allocation ends exactly at the last requested float, including
    // the case in which that float belongs to the tail of a wide input.
    for (u32 k=32; k<=4096; k+=32) {
      check_shape(n,k,k);
      check_shape(n,k,4480);
    }
  }
  printf("PASS min=%d n=1..16 k=32..4096 stride=k/4480 layouts=4096\n", SARA_QUAD_MIN);
}
