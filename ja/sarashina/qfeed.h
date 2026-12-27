// A synchronous up readout, followed immediately by paired down. Keep
// both rows intact for the row-ordered kernel and CPU, and prepare the
// independent raw suffix input. No GPU launch until all stores complete.
#if QWEN_ROW != 2 || QWEN_SETUP != 3 || !defined(QWEN_ROW_WIDE)
#error FFN feed needs two full 4608-row panels and staged down
#endif
u32 hal_q_feed(float *gate, const float *up) {
  if (q_error || q_pending || !gate || up!=q_result) return 12;
  enum { body=4608, width=4864 };
  _Static_assert(QCols >= width, "interleaved down input");
  q_previous_input_type=~0u;
#ifdef QWEN_FEED_TILE
  extern u32 qw_mul_checked(const float *,float *,u32);
  enum { feed_step=256 };
  _Static_assert(feed_step>0 && feed_step%16==0 && body%feed_step==0, "complete aligned tiles");
  for (u32 i=0;i<body;i+=feed_step) {
    if (qw_mul_checked(up+i,gate+i,feed_step) ||
        qw_mul_checked(up+body+i,gate+width+i,feed_step)) return 14;
    qw_interleave2(q_input+2*i,gate+i,gate+width+i,feed_step);
  }
#else
  extern u32 qw_feed_checked(float *,const float *,float *);
  if (qw_feed_checked(gate,up,q_input)) return 14;
#endif
  // These 256 products per position were completed separately during gate.
  qw_interleave2(q_input+2*body,gate+body,gate+width+body,width-body);
  q_raw_tag(gate,2,width,width);
  q_previous_input_type=0;
  return 0;
}
