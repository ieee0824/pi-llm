// CDC control transfers for the RAM development receiver. The host may
// re-open the port for each operation. Never turn temporary IN backpressure
// into a protocol stall, or lose the final zero-length status packet.
static struct {
  byte packet[64], coding[7];
  unsigned len;
  int queued, setting;
} ep0;

static void ep0_clear(void) {
  ep0.queued = ep0.setting = line_pending = remaining = 0;
}

static int ep0_busy(void) {
  return ep0.queued || ep0.setting || line_pending || remaining;
}

// All packets here fit EP0. If IN is still busy, save the bytes, not a
// pointer (GET_CONFIGURATION/GET_STATUS use a local buffer in control()).
static void ep0_send(const byte *p, unsigned n) {
  if (tx(IN0, p, n))
    return;
  for (unsigned i = 0; i < n; ++i)
    ep0.packet[i] = p[i];
  ep0.len = n;
  ep0.queued = 1;
}

static void ep0_poll(void) {
  if (ep0.queued) {
    if (tx(IN0, ep0.packet, ep0.len))
      ep0.queued = 0;
  } else if (remaining && (U(IN0 + 8) & 1) && tx(IN0, tail, remaining)) {
    remaining = 0;
  }
}

// Only a *new* SETUP supersedes an already enabled control IN. Follow the
// DWC2 slave-mode SNAK -> INEPNE -> EPDIS -> EPDISD sequence, with bounds.
// Never disable the bulk endpoints or flush their FIFOs.
static int ep0_abort_in(void) {
  if (!(U(IN0) & BIT(31)))
    return 1;
  u32 start = NOW;
  U(IN0) |= NAK;
  while (!(U(IN0 + 8) & BIT(6)) && (U(IN0) & BIT(31)))
    if (NOW - start >= 1000)
      return 0;
  if (U(IN0) & BIT(31)) {
    U(IN0) |= BIT(30);
    while (!(U(IN0 + 8) & BIT(1)))
      if (NOW - start >= 2000)
        return 0;
    U(IN0 + 8) = BIT(1);
  }
  return flush(BIT(5)); // Tx FIFO 0
}

static void ep0_line_done(void) {
  int valid = line_pending == 2;
  line_pending = 0;
  if (!valid) {
    stall();
    return;
  }
  for (unsigned i = 0; i < sizeof line; ++i)
    line[i] = ep0.coding[i];
  ep0_send(0, 0);
}
