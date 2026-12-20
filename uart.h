// BCM2835 PL011, GPIO14 ALT0. Transmit only, 48 MHz / (16 * 115200).
#define REG(addr) (*(volatile unsigned *)(addr))
#define UART(offset) REG(0x20201000 + (offset))
static void init(void) {
    UART(0x30) = 0;
    REG(0x20200004) = (REG(0x20200004) & ~(7u << 12)) | (4u << 12);
    UART(0x44) = 0x7ff;
    UART(0x24) = 26;
    UART(0x28) = 3;
    UART(0x2c) = 0x70;
    UART(0x30) = 0x101;
}
static void send(char c) {
    while (UART(0x18) & 0x20) {}
    UART(0) = c;
}
