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
#if defined(WM4_COMPARE)
static unsigned wm4_request, wm4_custom;
#endif
#ifdef PIXEL_A
// Optional first word 0x8001..0x8400 requests an exact output length.
// A malformed or incomplete frame must never change the running request.
enum { PIXEL_MAX_OUTPUT = 1024 };
static unsigned requested_length, custom_output;
#if PIXEL_QPU
static int requested_cpu, custom_cpu;
#endif
#endif

#if PIXEL_QPU
#include "qpu/upload.h"
#endif
static void receive_byte(unsigned char c) {
#if PIXEL_QPU
  if (upload_byte(c)) return;
#endif
  if (c == ':') {
#if defined(WM4_COMPARE)
    wm4_request = 0;
#endif
#ifdef PIXEL_A
    requested_length = 0;
#if PIXEL_QPU
    requested_cpu = 0;
#endif
#endif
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
#if defined(WM4_COMPARE)
        wm4_custom = wm4_request;
#endif
#ifdef PIXEL_A
        custom_output = requested_length;
#if PIXEL_QPU
        custom_cpu = requested_cpu;
#endif
#endif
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
#if defined(WM4_COMPARE)
      if (!count && !wm4_request && value >= 0x9b01 && value <= 0x9b04) {
        wm4_request = value - 0x9b00;
        value = digits = 0;
        return;
      }
#endif
#ifdef PIXEL_A
#if PIXEL_QPU
      if (!count && !requested_length && !requested_cpu && value == 0x9001) {
        requested_cpu = 1;
        value = digits = 0;
        return;
      }
#endif
      if (!count && !requested_length && value > 0x8000 &&
          value <= 0x8000 + PIXEL_MAX_OUTPUT) {
        requested_length = value - 0x8000;
        value = digits = 0;
        return;
      }
#endif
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
#if PIXEL_QPU
  if (c == 'G') command = 'G';
#endif
  if (c == '!')
    ping = 1;
  if (c == 'r' || c == 'R')
    command = 'r';
  if (c == '?' || c == 'p')
    command = 'p';
}
