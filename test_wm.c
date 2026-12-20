// Score a validation example at every position with real ARM INT8 code.
// Compare to teacher-forced, strictly causal FP32 predictions from MLX.
#define generate boot_demo
#include "infer.c"
#undef generate
#ifdef MERGED
#include "ja/merged/reference.h"
#elif defined(HUNDRED)
#include "ja/hundred/reference.h"
#elif defined(TEN)
#include "ja/ten/reference.h"
#else
#include "ja/wm/reference.h"
#endif

void generate(void) {
  init();
#ifdef TEN
  cache_on();
#ifdef MERGED
  print("pi-llm / ja-wm45\n検証");
#elif defined(HUNDRED)
  print("pi-llm / ja-wm100\n検証");
#else
  print("pi-llm / ja-wm10\n検証");
#endif
#else
  print("pi-llm / ja-wm\n検証");
#endif
  for (unsigned p = 0; p < sizeof inputs / sizeof inputs[0] && inputs[p] > 0 && inputs[p] != 2; p++) {
    forward(inputs[p], p);
    norm(weights.final);
    project(V, D, logits, weights.embed, y);
    int best = 0;
    for (int i = 1; i < V; i++)
      if (logits[i] > logits[best])
        best = i;
    send(best == expected[p] ? '+' : '-');
  }
  print("\n[done]\n");
}
