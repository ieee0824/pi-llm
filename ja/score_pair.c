// Run the firmware's quantized forward pass on fixed held-out windows.
#include "../infer.c"
#include <stdio.h>
#include <stdint.h>
#include <math.h>
__asm__(".section __TEXT,__const\n.p2align 4\n.globl _weights\n_weights:\n"
#ifdef FOLD_ONLY
        ".incbin \"build/merged/fold/weights.bin\"\n"
#elif defined(MERGED)
        ".incbin \"ja/merged/weights.bin\"\n"
#else
        ".incbin \"ja/hundred/weights.bin\"\n"
#endif
        ".text\n");
int main(void) {
  uint16_t row[64];
  int correct=0, count=0, n=0;
  double sum=0;
  while (fread(row, sizeof *row, 64, stdin)==64) {
    if (row[0]!=1) return 1;
    int hits=0;
    double loss=0;
    for (int p=0;p<63;p++) {
      int id=row[p+1];
      if (id<3 || id>=V) return 1;
      forward(row[p],p);
      norm(weights.final);
      project(V,D,logits,weights.embed,y);
      int best=0;
      for (int j=1;j<V;j++) if (logits[j]>logits[best]) best=j;
      double z=0;
      for (int j=0;j<V;j++) z+=exp((double)logits[j]-logits[best]);
      loss+=log(z)+logits[best]-logits[id];
      hits+=best==id;
    }
    sum+=loss;
    correct+=hits;
    count+=63;
    printf("%d %d %.9f\n",++n,hits,loss);
    fflush(stdout);
  }
  if(n!=128 || !isfinite(sum)) return 1;
  printf("total %d/%d accuracy %.6f NLL %.8f\n",correct,count,(double)correct/count,sum/count);
}
