// W + 8 hex alphabet CRC + 8 hex data CRC + exactly WM_BYTES in hex + LF.
// Neither incoming bytes nor lengths can select a target memory address.
static byte staging[WM_BYTES] __attribute__((aligned(32)));
static u32 upload_n, upload_dict, upload_expected, upload_half;
static int upload_state, upload_valid;

static int upload_byte(byte c) {
  if (c == 'W') {
    receiving = 0;
    streaming = 0;
    command = 'W';
    upload_state = 1;
    upload_valid = 0;
    upload_n = upload_dict = upload_expected = 0;
    return 1;
  }
  if (!upload_state)
    return 0;
  if (c == '!') {
    upload_state = 0;
    return 0;
  }
  if (c == '\n') {
    upload_valid = upload_state == 1 && upload_n == 16 + WM_BYTES * 2 &&
                   upload_dict == PIXEL_ALPHABET_CRC;
    upload_state = 0;
    command = 'U';
    return 1;
  }
  if (upload_state < 0)
    return 1;
  u32 x;
  if (c >= '0' && c <= '9')
    x = c - '0';
  else if (c >= 'a' && c <= 'f')
    x = c - 'a' + 10;
  else {
    upload_state = -1;
    return 1;
  }
  if (upload_n < 8)
    upload_dict = 16 * upload_dict + x;
  else if (upload_n < 16)
    upload_expected = 16 * upload_expected + x;
  else if (upload_n >= 16 + WM_BYTES * 2)
    upload_state = -1;
  else if (upload_n & 1)
    staging[(upload_n - 16) / 2] = upload_half | x;
  else
    upload_half = x << 4;
  upload_n++;
  return 1;
}
