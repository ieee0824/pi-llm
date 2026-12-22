// Select one model per request. No SD writes or model transfers. The two
// flat files differ only in the FFN, whose three matrix arrays are overlaid.
extern const WMByte wm4_start[], wm4_end[], wm4_q4[], wm4_q4_end[], wm4_ffn[],
    wm4_ffn_end[], wm4_w50[], wm4_w50_end[];

static int wm4_select(unsigned id) {
  if (id == 0 || id == 2)
    return wm4_bind(&weights, wm4_start, wm4_end);
  if (id == 4)
    return wm4_bind(&weights, wm4_w50, wm4_w50_end);
  if ((id != 1 && id != 3) || !wm4_bind(&weights, wm4_q4, wm4_q4_end))
    return 0;
  if (id == 1)
    return 1;
  WMReader rd = {wm4_ffn, wm4_ffn_end};
  for (int i = 0; i < L; ++i)
    if (!wm_read_matrix(&rd, &weights.gate[i], F, D, 0))
      return 0;
  for (int i = 0; i < L; ++i)
    if (!wm_read_matrix(&rd, &weights.down[i], D, F, 0))
      return 0;
  for (int i = 0; i < L; ++i)
    if (!wm_read_matrix(&rd, &weights.up[i], F, D, 0))
      return 0;
  return rd.p == rd.end;
}
