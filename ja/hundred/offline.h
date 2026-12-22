// Resumable Pi Zero W benchmark. Parse FAT32 read-only. Never allocate, edit
// the directory or touch a sector without checking its precise blank tag.
#include "sd_pio.h"
#include "../../build/hundred-compression/offline/frames.h"

enum { SD_BASE = 2048, SPC = 16, SECTORS = 32 };
static u32 log_lba[SECTORS];
static Sector log_data[SECTORS], scratch;
static u32 data_start, cluster_count, fat_size;
static u32 get16(const byte *p) { return p[0] | ((u32)p[1] << 8); }
static int valid_cluster(u32 c) { return c >= 2 && c - 2 < cluster_count; }
static u32 cluster_start(u32 c) { return data_start + (c - 2) * SPC; }
static u32 next_cluster(u32 c) {
  if (!valid_cluster(c) || c / 128 >= fat_size)
    return 0;
  // Require both FAT copies to agree on each link.
  u32 a = data_start - 2 * fat_size + c / 128;
  if (!sd_sector(a, &scratch, 0))
    return 0;
  u32 value = scratch.word[c % 128] & 0x0fffffff;
  if (!sd_sector(a + fat_size, &scratch, 0) ||
      (scratch.word[c % 128] & 0x0fffffff) != value)
    return 0;
  return value;
}

// Deliberately narrow geometry, matching the target card and test image.
static int log_locate(void) {
  const byte *b = scratch.b;
  if (!sd_sector(0, &scratch, 0) || get16(b + 510) != 0xaa55 ||
      (b[450] != 0x0c && b[450] != 0x0b) || wm_word(b + 454) != SD_BASE)
    return 0;
  u32 size = wm_word(b + 458);
  if (size < (1u << 20) || size > (1u << 26) ||
      !sd_sector(SD_BASE, &scratch, 0) || get16(b + 510) != 0xaa55 ||
      get16(b + 11) != 512 || b[13] != SPC || !get16(b + 14) || b[16] != 2 ||
      get16(b + 17) || get16(b + 22) || (get16(b + 40) & 128))
    return 0;
  fat_size = wm_word(b + 36);
  u32 total = wm_word(b + 32);
  if (!fat_size || fat_size > size / 3 || total > size)
    return 0;
  data_start = SD_BASE + get16(b + 14) + 2 * fat_size;
  if (data_start >= SD_BASE + total)
    return 0;
  cluster_count = (SD_BASE + total - data_start) / SPC;
  if (cluster_count < 65525 || cluster_count + 2 > fat_size * 128)
    return 0;
  u32 dir = wm_word(b + 44), start = 0, dirs[32], n = 0;
  for (; n < 32 && valid_cluster(dir); dir = next_cluster(dir)) {
    dirs[n++] = dir;
    for (u32 i = 0; i < SPC; ++i) {
      if (!sd_sector(cluster_start(dir) + i, &scratch, 0))
        return 0;
      for (u32 j = 0; j < 512; j += 32) {
        const byte *e = b + j;
        if (!e[0])
          goto found;
        if (e[11] & 0x1f)
          continue;
        u32 k = 0;
        while (k < 11 && e[k] == "WM4PI   LOG"[k])
          ++k;
        if (k != 11)
          continue;
        if (start || wm_word(e + 28) != SECTORS * 512)
          return 0;
        start = get16(e + 26) | (get16(e + 20) << 16);
      }
    }
    u32 next = next_cluster(dir);
    if (next >= 0x0ffffff8)
      goto found;
  }
  return 0;
found:
  if (!valid_cluster(start))
    return 0;
  u32 end = next_cluster(start);
  if (!valid_cluster(end) || end == start || next_cluster(end) < 0x0ffffff8)
    return 0;
  for (u32 i = 0; i < n; ++i)
    if (dirs[i] == start || dirs[i] == end)
      return 0;
  for (u32 i = 0; i < SPC; ++i) {
    log_lba[i] = cluster_start(start) + i;
    log_lba[SPC + i] = cluster_start(end) + i;
  }
  return 1;
}

static int is_blank(u32 i) {
  if (i >= SECTORS || !sd_sector(log_lba[i], &scratch, 0))
    return 0;
  for (u32 j = 0; j < 512; ++j) {
    byte expected = j < sizeof wm4_tag - 1 ? wm4_tag[j]
                    : j == sizeof wm4_tag - 1 ? i + 1 : 0;
    if (scratch.b[j] != expected)
      return 0;
  }
  return 1;
}
static int commit_sector(u32 i) {
  if (!is_blank(i) || !sd_sector(log_lba[i], &log_data[i], 1) ||
      !sd_sector(log_lba[i], &scratch, 0))
    return 0;
  for (int j = 0; j < 128; ++j)
    if (scratch.word[j] != log_data[i].word[j])
      return 0;
  return 1;
}

static u32 log_crc(const byte *p, u32 len) {
  u32 hash = ~0u;
  for (u32 i = 0; i < len; ++i) {
    hash ^= p[i];
    for (u32 j = 0; j < 8; ++j)
      hash = (hash >> 1) ^ ((0u - (hash & 1)) & 0xedb88320u);
  }
  return ~hash;
}

static void sd_uart(const char *s) {
  while (*s)
    send(*s++);
}

// Skip only a consecutive prefix of complete, numbered, CRC-checked records.
// A partial write, a gap or a completed file disarms the whole run.
static u32 first_unused(void) {
  u32 i = 0;
  for (; i < SECTORS; i += 2) {
    if (is_blank(i))
      break;
    Sector *r = &log_data[i];
    if (!sd_sector(log_lba[i], r, 0) ||
        !sd_sector(log_lba[i + 1], r + 1, 0))
      return SECTORS;
    for (u32 j = 0; j < 8; ++j)
      if (r->b[j] != "WM4DONE1"[j])
        return SECTORS;
    if (r->word[2] != i / 2 || !r->word[3] || !r->word[4] ||
        r->word[4] > 1000 ||
        log_crc((byte *)log_data + i * 512, 1020) != r[1].word[127])
      return SECTORS;
  }
  for (u32 j = i; j < SECTORS; ++j)
    if (!is_blank(j))
      return SECTORS;
  return i;
}

// The same parser, prompt frames, sampler, fingerprint and timer as USB.
// SD traffic stays outside both timers. Never rewrite completed records.
static int offline_run(void) {
  if (!sd_init() || !log_locate()) {
    sd_uart("WM4 SD unavailable\r\n");
    return -1;
  }
  u32 first = first_unused();
  if (first == SECTORS) {
    sd_uart("WM4 SD not armed\r\n");
    return 0;
  }
  sd_uart("WM4 SD armed\r\n");
  for (u32 i = first / 2; i < 16; ++i) {
    for (const char *p = wm4_frames[i]; *p; ++p)
      receive_byte(*p);
    if (command != 'c' || !wm4_custom || wm4_custom > 4)
      return -1;
    command = 0;
    u32 t = NOW;
    story(custom, custom_len);
    u32 elapsed = NOW - t;
    if (generated != 16 || !produced || produced > 1000)
      return -1;
    u32 k = i * 2;
    byte *p = (byte *)log_data + k * 512;
    for (int j = 0; j < 8; ++j)
      p[j] = "WM4DONE1"[j];
    log_data[k].word[2] = i;
    log_data[k].word[3] = elapsed;
    log_data[k].word[4] = produced;
    for (u32 j = 0; j < produced; ++j)
      p[20 + j] = transcript[j];
    log_data[k + 1].word[127] = log_crc(p, 1020);
    // The first sector carries the header. Publish it last.
    if (!commit_sector(k + 1) || !commit_sector(k)) {
      sd_uart("WM4 SD write failed\r\n");
      return -1;
    }
  }
  sd_uart("WM4 SD verified\r\n");
  return 1;
}
