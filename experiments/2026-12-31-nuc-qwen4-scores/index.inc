// One worker, one token per call. Save the same four dot products for both roundings.
                float fused = 0.0f;
                for (int h = 0; h < n_head; ++h) {
                    float qk = 0.0f;
                    const float * q_row = (float *) ((char *) q->data + h*nbq1 + t*nbq2 + s*nbq3);
                    ggml_vec_dot_f32(n_embd, &qk, 0, q_row, 0, k_row_f32, 0, 1);
                    const float v = MAX(qk, 0.0f);
                    volatile float term = v * w_row[h];
                    score += term;
                    fused = __builtin_fmaf(v,w_row[h],fused);
                }
                if (record_pair) fprintf(stderr,"PAIR %d %a %a %a\n",
                        ik, score, fused, GGML_CPU_FP16_TO_FP32(m_row[ik]));
