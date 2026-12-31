// Host-only CPU reference and tokenizer. Links llama.cpp e7cf044.
// Use one input position per call, explicit positions and no sampling.
#include "llama.h"
#include "ggml-backend.h"
#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <fstream>
#include <iostream>
#include <limits>
#include <memory>
#include <sstream>
#include <stdexcept>
#include <string>
#include <vector>

static constexpr int max_ctx = 32768;
static constexpr int vocab_size = 248320;

static void check(bool v, const char *s) {
    if (!v)
        throw std::runtime_error(s);
}

static std::vector<llama_token> ids(std::istream &f) {
    std::vector<llama_token> v;
    int i;
    while (f >> i) {
        check(i >= 0 && i < vocab_size && v.size() < max_ctx, "id out of range");
        v.push_back(i);
    }
    check(f.eof() && !v.empty(), "missing ids");
    return v;
}

static void append(const llama_vocab *v, std::vector<llama_token> &tokens, const std::string &s,
                   bool special) {
    std::vector<llama_token> t(max_ctx);
    check(!s.empty() && s.size() < 262144, "prompt bytes");
    const int n = llama_tokenize(v, s.data(), s.size(), t.data(), t.size(), false, special);
    check(n > 0 && tokens.size() + n <= max_ctx, "prompt length");
    tokens.insert(tokens.end(), t.begin(), t.begin() + n);
}

static std::string piece(const llama_vocab *v, llama_token i) {
    char buf[8192];
    int n = llama_token_to_piece(v, i, buf, sizeof(buf), 0, true);
    check(n >= 0 && size_t(n) <= sizeof(buf), "piece size");
    return std::string(buf, n);
}

static void text_mode(const llama_vocab *v, const std::string &mode) {
    if (mode == "pieces") {
        for (int i = 0; i < vocab_size; i++) {
            auto t = piece(v, i);
            uint32_t len = t.size();
            std::cout.write(reinterpret_cast<const char *>(&len), 4);
            std::cout.write(t.data(), len);
        }
    } else if (mode == "decode") {
        for (auto i : ids(std::cin))
            if (!llama_vocab_is_eog(v, i))
                std::cout << piece(v, i);
    } else if (mode == "eog") {
        for (int i = 0; i < vocab_size; ++i)
            if (llama_vocab_is_eog(v, i))
                std::cout << i << ' ';
        std::cout << '\n';
    } else {
        std::ostringstream text;
        text << std::cin.rdbuf();
        std::vector<llama_token> tokens;
        if (mode == "encode") {
            // Tokenize across all ordinary whitespace boundaries. A caller
            // cannot introduce another role or a control token in the body.
            const std::string body = "user\n" + text.str();
            append(v, tokens,
                   "<|im_start|>system\nReasoning effort is set to off.<|im_end|>\n<|im_start|>",
                   true);
            append(v, tokens, body, false);
            append(v, tokens, "<|im_end|>\n<|im_start|>assistant\n<think></think>", true);
        } else {
            check(mode == "raw", "unknown operation");
            append(v, tokens, text.str(), true);
        }
        for (auto t : tokens)
            std::cout << t << ' ';
        std::cout << '\n';
    }
}

struct Trace {
    std::ofstream data;
    size_t pos = 0;
    bool failed = false;
};

static bool capture(ggml_tensor *t, bool ask, void *context) {
    auto &trace = *static_cast<Trace *>(context);
    if (ask) {
        const std::string n = ggml_get_name(t);
        if (t->type != GGML_TYPE_F32 && t->type != GGML_TYPE_I32)
            return false;
        if (n.empty() || ggml_nbytes(t) > 4u * 1024 * 1024 || ggml_nelements(t) > 65536)
            return false;
        for (const char *key :
             {"hc_", "ple_", "l_last", "ffn_moe", "ffn_shexp", "ffn_out", "linear_attn", "conv_",
              "beta_", "final_output", "attn_output", "gate-", "Qcur", "Kcur", "attn_gated",
              "shared_expert", "result_norm"}) {
            if (n.find(key) == 0)
                return true;
        }
        return false;
    }
    std::vector<uint8_t> raw(ggml_nbytes(t));
    ggml_backend_tensor_get(t, raw.data(), 0, raw.size());
    trace.data << trace.pos << ' ' << ggml_get_name(t) << ' ' << ggml_nelements(t) << '\n';
    for (int i3 = 0; i3 < t->ne[3]; i3++)
        for (int i2 = 0; i2 < t->ne[2]; i2++)
            for (int i1 = 0; i1 < t->ne[1]; i1++)
                for (int i0 = 0; i0 < t->ne[0]; i0++) {
                    size_t index = i3 * t->nb[3] + i2 * t->nb[2] + i1 * t->nb[1] + i0 * t->nb[0];
                    if (index + 4 > raw.size()) {
                        trace.failed = true;
                        return false;
                    }
                    float f;
                    if (t->type == GGML_TYPE_I32) {
                        int32_t x;
                        std::memcpy(&x, raw.data() + index, 4);
                        f = float(x);
                    } else
                        std::memcpy(&f, raw.data() + index, 4);
                    trace.data.write(reinterpret_cast<const char *>(&f), 4);
                }
    trace.failed = !trace.data;
    return !trace.failed;
}

static uint32_t bits(float x) {
    uint32_t i;
    std::memcpy(&i, &x, 4);
    return i;
}

static void reference(llama_model *model, const llama_vocab *v, int limit, const char *output,
                      const char *trace_path, bool all_scores) {
    Trace trace;
    auto input = ids(std::cin);
    check(limit >= 1 && limit <= 1024 && input.size() + limit - 1 <= max_ctx, "context overflow");
    auto p = llama_context_default_params();
    const auto positions = input.size() + limit - 1;
    p.n_ctx = positions > 4096 ? max_ctx : (positions > 2048 ? 4096 : 2048);
    p.n_batch = 32;
    p.n_ubatch = 32;
    p.n_threads = 1;
    p.n_threads_batch = 1;
    p.type_k = p.type_v = p.type_act = GGML_TYPE_F32;
    p.op_offload = p.offload_kqv = false;
    p.flash_attn_type = LLAMA_FLASH_ATTN_TYPE_DISABLED;
    if (trace_path) {
        trace.data.open(trace_path, std::ios::binary);
        check(trace.data.good(), "open trace");
        p.cb_eval = capture;
        p.cb_eval_user_data = &trace;
    }
    auto *ctx = llama_init_from_model(model, p);
    check(ctx, "reference context");
    auto *batch = llama_batch_ext_init(ctx);
    check(batch, "reference batch");
    std::ofstream scores(output, std::ios::binary);
    check(scores.good(), "open scores");
    size_t prompt = input.size();
    for (size_t pos = 0; pos < input.size(); pos++) {
        trace.pos = pos;
        llama_batch_ext_clear(batch);
        int idx = llama_batch_ext_add_token(batch, 0, input[pos]);
        check(idx == 0, "single token");
        const llama_pos coord = pos;
        check(llama_batch_ext_set_pos(batch, idx, &coord), "position");
        bool project = pos + 1 >= prompt;
        check(llama_batch_ext_set_output_logits(batch, idx, project), "output request");
        check(llama_process(ctx, LLAMA_PROCESS_TYPE_DECODE, batch) == 0 && !trace.failed, "process");
        if (!project)
            continue;
        const float *s = llama_get_logits_ith(ctx, 0);
        check(s, "no logits");
        int a = -1, b = -1;
        for (int i = 0; i < vocab_size; i++) {
            check(std::isfinite(s[i]), "invalid logit");
            if (a < 0 || s[i] > s[a]) {
                b = a;
                a = i;
            } else if (b < 0 || s[i] > s[b])
                b = i;
        }
        if (all_scores || pos + 1 == prompt) {
            scores.write(reinterpret_cast<const char *>(s), vocab_size * sizeof(float));
            check(!scores.fail(), "write logits");
        }
        std::printf("TOKEN %zu %d %d %08x %08x\n", pos, a, b, bits(s[a]), bits(s[b]));
        std::fflush(stdout);
        if (llama_vocab_is_eog(v, a) || pos + 2 - prompt >= size_t(limit))
            break;
        input.push_back(a);
    }
    scores.close();
    check(!scores.fail(), "close logits");
    llama_batch_ext_free(batch);
    llama_free(ctx);
    if (trace_path) {
        trace.data.close();
        check(!trace.data.fail(), "write trace");
    }
}

int main(int argc, char **argv) try {
    check(argc >= 3,
          "usage: reference FIRST.gguf {encode|raw|decode|pieces|eog|(run|run-all) LIMIT LOGITS [TRACE]}");
    std::string mode = argv[2];
    const bool evaluate = mode == "run" || mode == "run-all";
    check(evaluate ? (argc == 5 || argc == 6) : argc == 3, "arguments");
    llama_backend_init();
    auto p = llama_model_default_params();
    p.n_gpu_layers = 0;
    p.use_extra_bufts = false;
    p.load_mode = evaluate ? LLAMA_LOAD_MODE_MMAP : LLAMA_LOAD_MODE_NONE;
    p.lazy_mode = LLAMA_LAZY_MODE_AUTO;
    p.vocab_only = !evaluate;
    // Only the first split is needed for the vocabulary. A FILE pointer
    // tells the loader to read just this GGUF, with no follow-up opens.
    // The reference forward pass always uses the full split-aware loader.
    std::unique_ptr<FILE, decltype(&std::fclose)> first(nullptr, &std::fclose);
    if (p.vocab_only) {
        first.reset(std::fopen(argv[1], "rb"));
        check(first != nullptr, "vocabulary metadata");
    }
    auto *model = p.vocab_only ? llama_model_load_from_file_ptr(first.get(), p)
                               : llama_model_load_from_file(argv[1], p);
    check(model, "model");
    auto *v = llama_model_get_vocab(model);
    check(v && llama_vocab_n_tokens(v) == vocab_size, "vocabulary");
    if (evaluate)
        reference(model, v, std::stoi(argv[3]), argv[4], argc > 5 ? argv[5] : nullptr,
                  mode == "run-all");
    else
        text_mode(v, mode);
    llama_model_free(model);
    llama_backend_free();
    return 0;
} catch (const std::exception &e) {
    std::fprintf(stderr, "reference: %s\n", e.what());
    return 1;
}
