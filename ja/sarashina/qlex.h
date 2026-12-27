// The original QW41 embedding alone occupies complete 768-row panels.
// Keep 4 output slots contiguous and advance by 16 bytes per code/scale.
// 192 independent streams per panel. Other matrices, including the search
// sketch, must never use this layout.
#if !defined(QWEN_ROW_WIDE) || !defined(QWEN_FLOW) || QWEN_ISSUE!=2 || QWEN_SETUP!=3 || !defined(QWEN_RESCUE)
#error QW41 lexical panels require matching full and projected kernels
#endif
enum { QLexRow = 4*560, QLexPanel = 768*560 };
static inline int q_lex_panel(const byte *codes,u32 rows,u32 k) {
  extern unsigned char __model_start[];
  const u32 off=(u32)codes-((u32)__model_start+64);
  return k==896 && rows && rows<=149760 && rows%768==0 &&
         off<=(149760-rows)*560 && off%QLexPanel==0;
}
static inline u32 q_lex_offset(u32 r) {
  return r/768*QLexPanel + r%192*QLexRow + r%768/192*4;
}
static inline void q_lex_prefill(u32 *u,u32 start) {
  u[2]=start;
  u[3]=start+64;
  u[5]=QLexRow;
  u[6]=QLexPanel-12;
  u[13]=u[14]=4;
  u[18]=16;
  u[19]=80;
  u[20]=32;
}
static const u32 QALIGN q_lex1[]={
#include "gemv4qwenlex1.inc"
};
static const u32 QALIGN q_lex2[]={
#include "gemv4qwenlex2.inc"
};
static const u32 QALIGN q_lexrank1[]={
#include "gemv4qwenlexrank1.inc"
};
static const u32 QALIGN q_lexrank2[]={
#include "gemv4qwenlexrank2.inc"
};
static const u32 QALIGN q_lexpair[]={
#include "gemv4qwenlexpair.inc"
};
static const u32 QALIGN q_lexquad[]={
#include "gemv4qwenlexquad.inc"
};
