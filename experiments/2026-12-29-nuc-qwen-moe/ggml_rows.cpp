// Independent kernel checks against the pinned GGML CPU build.
// Inputs are synthetic. No model or GPU is loaded.
#include "ggml.h"
#include "ggml-cpu.h"
#include <cassert>
#include <cstdint>
#include <cstring>
#include <vector>

extern "C" void baseline(int type, int n, const uint8_t *row, const float *src, float *weights,
                         float *act, float *dot) {
    static const bool initialized = []() {
        ggml_cpu_init();
        return true;
    }();
    assert(initialized && n > 0 && n % 256 == 0 && n <= 8192);
    const auto kind = static_cast<ggml_type>(type);
    assert(kind == GGML_TYPE_IQ4_NL || kind == GGML_TYPE_Q4_K || kind == GGML_TYPE_Q8_0);
    const auto *wt = ggml_get_type_traits(kind);
    assert(wt && wt->to_float);
    wt->to_float(row, weights, n);
    if (kind == GGML_TYPE_IQ4_NL)
        return;
    const auto *cpu = ggml_get_type_traits_cpu(kind);
    assert(cpu && cpu->vec_dot);
    const auto rhs = cpu->vec_dot_type;
    assert(rhs == (kind == GGML_TYPE_Q4_K ? GGML_TYPE_Q8_K : GGML_TYPE_Q8_0));
    const auto *quant = ggml_get_type_traits_cpu(rhs);
    assert(quant && quant->from_float);
    std::vector<uint8_t> packed(ggml_row_size(rhs, n), 0);
    quant->from_float(src, packed.data(), n);
    if (rhs == GGML_TYPE_Q8_K) {
        // Q8_K is intermediate-only, without a to_float callback on some
        // ggml versions. Scales are four bytes, followed by 256 signed bytes.
        const size_t stride = ggml_row_size(rhs, 256);
        assert(stride == 4 + 256 + 32);
        for (int at = 0; at < n; at += 256) {
            const auto *p = packed.data() + (at / 256) * stride;
            float scale;
            std::memcpy(&scale, p, 4);
            for (int j = 0; j < 256; ++j)
                act[at + j] = scale * int8_t(p[4 + j]);
        }
    } else {
        ggml_get_type_traits(rhs)->to_float(packed.data(), act, n);
    }
    cpu->vec_dot(n, dot, 0, row, 0, packed.data(), 0, 1);
}
