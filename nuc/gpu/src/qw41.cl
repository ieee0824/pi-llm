// Built with Qwen. QW41 C, 16-row panels, 2048 columns.
// One work item owns each output row. All four kernels preserve the CPU's
// order of groups and the three FP32 rounding points within each group.
#pragma OPENCL FP_CONTRACT OFF

inline void project(__global const uint *restrict w,
                    __constant const uint *restrict input,
                    __global uint *restrict out, uint first, uint count, uint width) {
    const uint i = get_global_id(0);
    if (i >= count) return;
    const uint row = first + i;
    const uint base = (row / 16u) * (64u * 80u) + row % 16u;
    float acc[4] = {0,0,0,0};
    for (uint g = 0; g < 64; ++g) {
        __global const uint *block = w + base + g * 80u;
        int dot[4] = {0,0,0,0};
        // Each dword contains four even and four odd nibbles. Values are
        // unsigned, activations signed. Unsigned shifts avoid signed overflow.
        #pragma unroll
        for (uint b = 0; b < 4; ++b) {
            const uint packed = block[b * 16];
            #pragma unroll
            for (uint j = 0; j < 4; ++j) {
                uint q = packed >> (j * 4);
                const int a = (int)(q & 15u);
                const int b1 = (int)((q >> 16) & 15u);
                #pragma unroll
                for (uint k = 0; k < width; ++k) {
                    uint pair = input[(k * 64 + g) * 18 + 4 * b + j];
                    dot[k] += a * (as_int(pair << 16) >> 16) + b1 * (as_int(pair) >> 16);
                }
            }
        }
        const float scale = as_float(block[64]);
        #pragma unroll
        for (uint k = 0; k < width; ++k) {
            const uint at = (k * 64 + g) * 18;
            const int corrected = dot[k] - as_int(input[at + 16]);
            const float scaled = convert_float_rte(corrected) * as_float(input[at + 17]);
            const float term = scaled * scale;
            acc[k] = acc[k] + term;
        }
    }
    #pragma unroll
    for (uint k = 0; k < width; ++k) out[1 + k * count + i] = as_uint(acc[k]);
}

#define HEAD(W) \
    __kernel void head##W(__global const uint *w, __constant const uint *input, \
                          __global uint *out, uint first, uint count) { \
        project(w, input, out, first, count, W); \
    }
HEAD(1)
HEAD(2)
HEAD(3)
HEAD(4)
