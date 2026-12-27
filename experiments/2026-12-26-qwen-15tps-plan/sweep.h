// Private H24 image only. Same immutable QW41 alias and normal queue.
#if QWEN_READ != 2 || !defined(QWEN_ROW_WIDE)
#error This probe requires the tested wide read path
#endif
u32 hal_q_sweep(const byte *codes, u32 step) {
  const u32 lines=3360, bytes=12*lines*64;
  if(!q_initialized || q_error || q_pending || ((u32)codes & 3) ||
     !q_model_range(codes,bytes) || !step || step>12 || 12%step) return 12;
  for(u32 i=0;i<12;i++) {
    const u32 start=(i/step)*lines*step+i%step;
    if (start+(lines-1)*step>=12*lines) return 12;
    u32 *u=q_uniforms[i];
    u[0]=q_shared(q_result+16*i);
    u[1]=((u32)QWEN_READ<<30)|(u32)(codes+64*start);
    u[2]=step*64;
  }
  for(u32 i=0;i<192;i++) q_result[i]=__builtin_nanf("");
  q_publish();
  q_start(sweep_code,12);
  return 0;
}
