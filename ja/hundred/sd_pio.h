// Adapted from ieee0824/fmatrix, b52ba87, firmware/sd.h. Only included
// by the opt-in WM4 SD benchmark. Normal builds contain no card driver.
// BCM2835 SDHCI, 1-bit PIO for an SDHC card in the microSD socket.
#define E(off) REG(0x20300000u + (off))
#define GPIO(off) REG(0x20200000u + (off))
#define RESPONSE ((2u << 16) | BIT(19) | BIT(20))
static u32 sd_error;
static int sdwait(u32 reg, u32 mask, u32 target) {
  u32 t = NOW;
  while ((E(reg) & mask) != target)
    if (NOW - t > 500000) {
      sd_error = 0xe0000000 | reg;
      return 0;
    }
  return 1;
}
static int sd_clock(u32 div) {
  E(0x2c) = 0xe0001 | ((div & 255) << 8) | ((div & 768) >> 2);
  if (!sdwait(0x2c, 2, 2))
    return 0;
  E(0x2c) |= 4;
  delay(1000);
  return 1;
}
static int sd_interrupt(u32 mask) {
  u32 t = NOW;
  for (;;) {
    u32 v = E(0x30);
    if ((v & 0xffff8000) || NOW - t > 500000) {
      sd_error = v | (E(12) >> 24) << 8 | mask;
      return 0;
    }
    if (v & mask) {
      E(0x30) = mask;
      return 1;
    }
  }
}
static int sd_command(u32 id, u32 arg, u32 flags) {
  if (!sdwait(0x24, 3, 0))
    return 0;
  E(0x30) = ~0u;
  E(8) = arg;
  E(12) = id << 24 | flags;
  return sd_interrupt(1);
}
static int sd_init(void) {
  GPIO(16) = (GPIO(16) & 0xffffff) | 0x3f000000;
  GPIO(20) = (GPIO(20) & ~0xfffu) | 0xfff;
  GPIO(0x94) = 2;
  delay(10);
  GPIO(0x9c) = 0x3e0000;
  delay(10);
  GPIO(0x94) = 0;
  GPIO(0x9c) = 0;
  E(0x2c) = BIT(24);
  if (!sdwait(0x2c, 7 << 24, 0))
    return 0;
  E(0x28) = 0xf00;
  E(0x38) = 0;
  E(0x34) = ~0u;
  if (!sd_clock(512))
    return 0;
  delay(10000);
  if (!sd_command(0, 0, 0) || !sd_command(8, 0x1aa, RESPONSE) || (E(16) & 4095) != 0x1aa)
    return 0;
  u32 start = NOW;
  do {
    if (!sd_command(55, 0, RESPONSE) || !sd_command(41, 0x40ff8000, 2 << 16))
      return 0;
    if (E(16) & BIT(31))
      break;
    if (NOW - start > 1500000)
      return 0;
    delay(10000);
  } while (1);
  if (!(E(16) & BIT(30)) || !sd_command(2, 0, BIT(16) | BIT(19)) || !sd_command(3, 0, RESPONSE))
    return 0;
  u32 rca = E(16) & 0xffff0000;
#ifdef SARASHINA_USB
  sara_rca = rca;
#endif
  return rca && sd_command(7, rca, RESPONSE | BIT(16)) && sdwait(0x24, 2, 0) && sd_clock(8);
}
typedef union {
  u32 word[128];
  byte b[512];
} Sector;
static int sd_sector(u32 lba, Sector *p, int write) {
  E(4) = BIT(16) | 512;
  if (!sd_command(write ? 24 : 17, lba, RESPONSE | BIT(21) | (write ? 0 : 16)) ||
      !sd_interrupt(write ? 16 : 32))
    return 0;
  if (write) {
    for (u32 i = 0; i < 128; i++)
      E(32) = p->word[i];
  } else {
    for (u32 i = 0; i < 128; i++)
      p->word[i] = E(32);
  }
  return sd_interrupt(2) && sdwait(0x24, 2, 0);
}
