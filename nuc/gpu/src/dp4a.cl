// Same QW41 weights, group order, zero point and FP32 rounding as qw41.cl.
// Each i16 activation is 256 * (signed high byte) + (unsigned low byte).
#pragma OPENCL FP_CONTRACT OFF

#ifndef PILLM_VERIFY_BYTES
// Pinned IGC 1.0.12504.6: accumulator first, then signed × unsigned/signed.
// This source is Intel-specific. ocloc + IGA verify the emitted instructions.
int __builtin_IB_dp4a_su(int, int, int) __attribute__((const));
int __builtin_IB_dp4a_ss(int, int, int) __attribute__((const));
#endif

inline int dot_low(int acc, char4 weight, uchar4 x) {
#ifdef PILLM_VERIFY_BYTES
    int4 p = convert_int4(weight) * convert_int4(x);
    return acc + p.s0 + p.s1 + p.s2 + p.s3;
#else
    return __builtin_IB_dp4a_su(acc, as_int(weight), as_int(x));
#endif
}

inline int dot_high(int acc, char4 weight, char4 x) {
#ifdef PILLM_VERIFY_BYTES
    int4 p = convert_int4(weight) * convert_int4(x);
    return acc + p.s0 + p.s1 + p.s2 + p.s3;
#else
    return __builtin_IB_dp4a_ss(acc, as_int(weight), as_int(x));
#endif
}

#ifdef PILLM_GATE
// 16 inputs occupy 73728 bytes. Use a global read-only buffer rather than
// relying on support for a constant buffer larger than 64 KiB.
#define INPUT_SPACE __global
#else
#define INPUT_SPACE __constant
#endif

inline void project(__global const uint *restrict w,
                    INPUT_SPACE const uint *restrict input,
                    __global uint *restrict out, uint first, uint count, uint width) {
#ifdef PILLM_GATE
    const uint offset = (get_global_id(0) / 11008u) * 4u;
    if (offset >= 16u || count != 11008u || first != 0u) return;
    const uint i = get_global_id(0) % 11008u;
    input += offset * (64u * 18u);
    out += offset * count;
#else
    const uint i = get_global_id(0);
#endif
    if (i >= count) return;
    const uint row = first + i;
    const uint base = (row / 16u) * (64u * 80u) + row % 16u;
    float acc[4] = {0,0,0,0};
    for (uint g = 0; g < 64; ++g) {
        __global const uint *block = w + base + g * 80u;
        int lo[4] = {0,0,0,0};
        int hi[4] = {0,0,0,0};
        #pragma unroll
        for (uint b = 0; b < 4; ++b) {
            const uint word = block[b * 16];
            const char4 a = as_char4(word & 0x0f0f0f0fu);
            const char4 c = as_char4((word >> 4) & 0x0f0f0f0fu);
            #pragma unroll
            for (uint k = 0; k < width; ++k) {
                INPUT_SPACE const uint *p = input + (k * 64 + g) * 18 + b * 4;
                lo[k] = dot_low(lo[k], a, as_uchar4(p[0]));
                hi[k] = dot_high(hi[k], a, as_char4(p[1]));
                lo[k] = dot_low(lo[k], c, as_uchar4(p[2]));
                hi[k] = dot_high(hi[k], c, as_char4(p[3]));
            }
        }
        const float scale = as_float(block[64]);
        #pragma unroll
        for (uint k = 0; k < width; ++k) {
            const uint at = (k * 64 + g) * 18;
            const int corrected = lo[k] + 256 * hi[k] - as_int(input[at + 16]);
            const float scaled = convert_float_rte(corrected) * as_float(input[at + 17]);
            const float term = scaled * scale;
            acc[k] = acc[k] + term;
        }
    }
    #pragma unroll
    for (uint k = 0; k < width; ++k) out[1 + k * count + i] = as_uint(acc[k]);
}

#ifdef PILLM_GATE
__kernel void gate16(__global const uint *w, __global const uint *input,
                     __global uint *out, uint first, uint count) {
    project(w, input, out, first, count, 4);
}
#else
#define HEAD(W) \
    __kernel void head##W(__global const uint *w, __constant const uint *input, \
                          __global uint *out, uint first, uint count) { \
        project(w, input, out, first, count, W); \
    }
HEAD(1)
HEAD(2)
HEAD(3)
HEAD(4)
#endif
