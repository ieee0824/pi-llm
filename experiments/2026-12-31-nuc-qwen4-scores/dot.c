// Host diagnostic only. Called on checked whole rows in the scratch build.
#include "ggml-cpu.h"
#include <assert.h>
void project_diag(int k, int n, const float *x, const void *rows, int nr, int stride, float *out) {
    enum ggml_type type = k ? GGML_TYPE_Q4_K : GGML_TYPE_Q8_0;
    const struct ggml_type_traits_cpu *tr = ggml_get_type_traits_cpu(type);
    const struct ggml_type_traits_cpu *q = ggml_get_type_traits_cpu(tr->vec_dot_type);
    _Alignas(64) unsigned char buffer[16384];
    assert(n>0 && n<=8192 && ggml_row_size(tr->vec_dot_type,n)<=sizeof buffer);
    assert(ggml_row_size(type,n)==(size_t)stride);
    q->from_float(x,buffer,n);
    for(int i=0;i<nr;i++)
        tr->vec_dot(n,out+i,0,(const char *)rows+(size_t)i*stride,0,buffer,0,1);
}
