// Native harness exercising the same quantized forward pass as the Pi.
// Input: sequences of uint16 token IDs, each ending in EOS.
#include "../infer.c"
#include <math.h>
#include <stdint.h>
#include <stdio.h>

__asm__(".section __TEXT,__const\n"
        ".p2align 4\n"
        ".globl _weights\n"
        "_weights:\n"
#ifdef TEN
        ".incbin \"ja/ten/weights.bin\"\n"
#else
        ".incbin \"ja/wm/weights.bin\"\n"
#endif
        ".text\n");

int main(void) {
  int token_id = 1, pos = 0, stories = 0, tokens = 0, correct = 0;
  double loss = 0, mean_batch = 0;
  int previous = 0;
  double previous_loss = 0;
  uint16_t target;
  while (fread(&target, sizeof target, 1, stdin) == 1) {
    if (target < 2 || target >= VOCAB_END || pos >= T)
      return 1;
    forward(token_id, pos++);
    norm(weights.final);
    project(V, D, logits, weights.embed, y);
    int best = 0;
    for (int j = 1; j < V; j++)
      if (logits[j] > logits[best])
        best = j;
    double sum = 0;
    for (int j = 0; j < V; j++)
      sum += exp(logits[j] - logits[best]);
    loss += log(sum) + logits[best] - logits[target];
    correct += best == target;
    tokens++;
    token_id = target;
    if (target == 2) {
      pos = 0;
      token_id = 1;
      if (++stories % 32 == 0) {
        double batch_loss = (loss - previous_loss) / (tokens - previous);
        if (stories == 32)
          printf("first 32 loss %.6f, %d correct out of %d\n", batch_loss, correct, tokens);
        mean_batch += batch_loss;
        previous_loss = loss;
        previous = tokens;
      }
    }
  }
  if (pos || stories != 256 || !isfinite(loss))
    return 1;
  printf("%d stories, %d targets, %d correct, mean batch loss %.6f\n", stories,
         tokens, correct, mean_batch / 8);
  return 0;
}
