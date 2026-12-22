#define generate production_entry
#include "../../infer.c"
#undef generate

static void frame(const char *text) {
  while (*text)
    receive_byte(*text++);
}

void generate(void) {
  init();
  cache_on();
  frame(":9b00\n:9b05\n:9b01\n:9b019b010003\n:00039b02\n");
  if (command)
    return;
  for (unsigned id = 1; id <= 4; ++id) {
    frame(":9b0");
    receive_byte('0' + id);
    for (unsigned i = 1; i < sizeof prompt / sizeof *prompt; i++)
      for (int shift = 12; shift >= 0; shift -= 4)
        receive_byte("0123456789abcdef"[(prompt[i] >> shift) & 15]);
    receive_byte('\n');
    if (command != 'c' || wm4_custom != id ||
        custom_len != sizeof prompt / sizeof *prompt)
      return;
    command = 0;
    story(custom, custom_len);
  }
  frame(":0003\n");
  if (command == 'c' && !wm4_custom) {
    produced = sent = 0;
    print("pi-llm / wm4\nnormal prompt restored\n[done]\n");
  }
}
