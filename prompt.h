// A colon starts a frame, followed by lowercase hex digits per ID
// and a newline. No payload byte can trigger a legacy single-key command.
#ifdef KIN
enum { MAX_PROMPT = 127, VOCAB_END = 22 };
#elif defined(WHITEMATTER)
enum { MAX_PROMPT = 80, VOCAB_END = WM_END };
#elif defined(JAPANESE)
enum { MAX_PROMPT = 80, VOCAB_END = 247 };
#else
enum { MAX_PROMPT = 127, VOCAB_END = 512 };
#endif
static int incoming[127], custom[128] = {1};
static unsigned custom_len, count, digits, value;
static int receiving;

static void receive_byte(unsigned char c) {
  if (c == ':') {
    receiving = 1;
    count = digits = value = 0;
    return;
  }
  if (receiving) {
    if (c == '\n') {
      if (receiving == 1 && count && !digits) {
        for (unsigned i = 0; i < count; ++i)
          custom[i + 1] = incoming[i];
        custom_len = count + 1;
        command = 'c';
      }
      receiving = 0;
      return;
    }
    if (receiving < 0)
      return;
    if (c >= '0' && c <= '9')
      value = value * 16 + c - '0';
    else if (c >= 'a' && c <= 'f')
      value = value * 16 + c - 'a' + 10;
    else {
      receiving = -1;
      return;
    }
#if defined(HUNDRED) || defined(PIXEL_A)
    const unsigned width = 4;
#else
    const unsigned width = 3;
#endif
    if (++digits == width) {
      if (count == MAX_PROMPT || value < 3 || value >= VOCAB_END) {
        receiving = -1;
        return;
      }
      incoming[count++] = value;
      value = digits = 0;
    }
    return;
  }
#if defined(ARM_FAST) && !defined(TEN)
  if (c == 'B') command='B';
#endif
  if (c == '!')
    ping = 1;
  if (c == 'r' || c == 'R')
    command = 'r';
  if (c == '?' || c == 'p')
    command = 'p';
}
