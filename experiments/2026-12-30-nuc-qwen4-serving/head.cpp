// Recompute two last-mixer variants with one fixed GGML CPU Q8_0 dot product.
// Compile with -ffp-contract=off. The only contraction is the explicit fma.
#include "ggml-cpu.h"
#include "ggml.h"
#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <vector>

namespace {
constexpr size_t width = 2048, vocab = 248320;
constexpr size_t bytes = width / 32 * 34;

void require(bool ok, const char *msg) {
    if (!ok)
        throw std::runtime_error(msg);
}

std::vector<float> read_values(size_t n) {
    std::vector<float> a(n);
    std::cin.read(reinterpret_cast<char *>(a.data()), n * sizeof(float));
    require(std::cin.good(), "incomplete comparison data");
    for (float v : a)
        require(std::isfinite(v), "non-finite input");
    return a;
}

void compare(const char *path) {
    const auto x = read_values(4 * width);
    const auto g = read_values(4 * width);
    const std::array targets{read_values(width), read_values(width)};
    const std::array scores{read_values(vocab), read_values(vocab)};
    require(std::cin.peek() == EOF, "trailing data");
    ggml_cpu_init();
    const auto *cpu = ggml_get_type_traits_cpu(GGML_TYPE_Q8_0);
    require(cpu && cpu->vec_dot && cpu->from_float && cpu->vec_dot_type == GGML_TYPE_Q8_0 &&
                ggml_row_size(GGML_TYPE_Q8_0, width) == bytes,
            "CPU Q8_0 kernel unavailable");
    alignas(64) uint8_t prepared[2][bytes] = {};
    for (int variant = 0; variant < 2; ++variant) {
        std::array<float, width> input{};
        size_t errors = 0;
        for (size_t i = 0; i < width; ++i) {
            float sum = 0;
            for (size_t j = i; j < 4 * width; j += width) {
                const float gate = 1.f / (1.f + std::exp(-g[j]));
                sum = variant ? std::fma(x[j], gate, sum) : sum + x[j] * gate;
            }
            input[i] = sum * 0.25f;
            errors += std::memcmp(&input[i], &targets[variant][i], sizeof(float)) != 0;
        }
        require(errors == 0, variant ? "fused input differs" : "separate input differs");
        cpu->from_float(input.data(), prepared[variant], width);
    }
    // Logical output.weight offset from catalogue.rs minus the first two
    // files' lengths from layout.py. No other model values are read.
    constexpr std::streamoff offset = 29947181984LL - 10948032LL - 27989660224LL;
    std::ifstream model(path, std::ios::binary | std::ios::ate);
    require(model && model.tellg() == 4897230240LL, "third GGUF length");
    model.seekg(offset);
    alignas(64) uint8_t row[bytes];
    std::array<size_t, 2> wrong{};
    for (size_t i = 0; i < vocab; ++i) {
        model.read(reinterpret_cast<char *>(row), bytes);
        require(model.good(), "short Q8 row");
        for (int variant = 0; variant < 2; ++variant) {
            float dot = 0;
            cpu->vec_dot(width, &dot, 0, row, 0, prepared[variant], 0, 1);
            wrong[variant] += std::memcmp(&dot, &scores[variant][i], sizeof(float)) != 0;
        }
    }
    require(!wrong[0] && !wrong[1], "fixed dot products did not reproduce both outputs");
    std::cout << "{\"matched_inputs\":[2048,2048],\"matched_scores\":[248320,248320],"
                 "\"changed_bytes\":[";
    bool any = false;
    for (size_t i = 0; i < bytes; ++i) {
        if (prepared[0][i] != prepared[1][i]) {
            std::cout << (any ? ", " : "") << "[" << i / 34 << "," << i % 34 << ","
                      << unsigned(prepared[0][i]) << "," << unsigned(prepared[1][i]) << "]";
            any = true;
        }
    }
    require(any, "no difference before the dot");
    std::cout << "]}\n";
}
} // namespace

int main(int argc, char **argv) {
    try {
        require(argc == 2, "expected third GGUF");
        compare(argv[1]);
        return 0;
    } catch (const std::exception &e) {
        std::cerr << e.what() << '\n';
        return 1;
    }
}
