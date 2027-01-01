// Mac-only Qwen2.5-Coder assistant. Each request supplies the entire current
// prefix in the assistant's vocabulary. The NUC decides which guesses to keep.
#include <llama.h>
#include <Accelerate/Accelerate.h>
#include <algorithm>
#include <charconv>
#include <cmath>
#include <cstdio>
#include <iomanip>
#include <iostream>
#include <memory>
#include <sstream>
#include <stdexcept>
#include <string>
#include <vector>

static void check(bool ok, const char *why) {
    if (!ok) throw std::runtime_error(why);
}

static int number(const std::string &s, int max) {
    int n = -1;
    const auto end = s.data() + s.size();
    auto r = std::from_chars(s.data(), end, n);
    check(r.ec == std::errc{} && r.ptr == end && n >= 0 && n <= max, "integer out of range");
    return n;
}

static void pieces(const llama_vocab *vocab) {
    std::vector<char> buf(1024);
    for (int i = 0; i < llama_vocab_n_tokens(vocab); ++i) {
        int n = llama_token_to_piece(vocab, i, buf.data(), buf.size(), 0, true);
        if (n < 0) {
            check(n >= -(1 << 20), "piece too long");
            buf.resize(-n);
            n = llama_token_to_piece(vocab, i, buf.data(), buf.size(), 0, true);
        }
        check(n >= 0 && size_t(n) <= buf.size(), "invalid piece");
        for (int b = 0; b < 4; ++b) std::cout.put(char((n >> (8*b)) & 255));
        std::cout.write(buf.data(), n);
    }
    check(std::cout.flush().good(), "write pieces failed");
}

struct Guess {
    llama_token id = -1;
    double probability = 0;
    llama_token second = -1;
    double runner_up = 0;
};

class Draft {
    llama_context *ctx;
    const llama_vocab *vocab;
    const size_t capacity;
    std::vector<float> tmp;
    std::vector<llama_token> tokens;
    // next[i] is conditioned on exactly tokens[0..i]. Interior prefill
    // rows don't have logits. Replay just that row if a rewind ends there.
    std::vector<Guess> next;

    Guess greedy() {
        const float *scores = llama_get_logits_ith(ctx, -1);
        check(scores, "missing logits");
        int n = static_cast<int>(tmp.size());
        auto best = std::max_element(scores, scores + n);
        check(std::isfinite(*best), "invalid top logit");
        float shift = -*best;
        vDSP_vsadd(scores, 1, &shift, tmp.data(), 1, n);
        vvexpf(tmp.data(), tmp.data(), &n);
        double denom = 0;
        for (float x : tmp) denom += x;
        check(std::isfinite(denom) && denom >= 1, "invalid normalization");
        const auto top = static_cast<llama_token>(best - scores);
        tmp[top] = 0;
        const auto second = std::max_element(tmp.begin(), tmp.end());
        return {top, 1.0 / denom, static_cast<llama_token>(second - tmp.begin()), *second / denom};
    }

    void trim(size_t keep) {
        if (tokens.size() == keep) return;
        check(llama_memory_seq_rm(llama_get_memory(ctx), 0, static_cast<llama_pos>(keep), -1),
              "cannot rewind draft KV");
        tokens.resize(keep);
        next.resize(keep);
    }

    void append(llama_token *ids, size_t count) {
        while (count) {
            const auto n = std::min<size_t>(count, llama_n_batch(ctx));
            check(n > 0 && n <= capacity - tokens.size(), "draft overflow");
            auto batch = llama_batch_get_one(ids, static_cast<int32_t>(n));
            check(llama_decode(ctx, batch) == 0, "draft decode failed");
            tokens.insert(tokens.end(), ids, ids + n);
            next.resize(tokens.size());
            ids += n;
            count -= n;
        }
        next.back() = greedy();
    }

public:
    Draft(llama_context *c, const llama_vocab *v, size_t limit)
        : ctx(c), vocab(v), capacity(limit), tmp(llama_vocab_n_tokens(v)) {
        check(llama_get_memory(ctx) && llama_n_ctx_seq(ctx) >= limit, "draft context size");
        tokens.reserve(limit);
        next.reserve(limit);
    }

    void request(std::vector<llama_token> &prefix, int k, bool branch) {
        size_t n = prefix.size();
        size_t common = 0;
        while (common < n && common < tokens.size() && tokens[common] == prefix[common]) ++common;
        // An existing speculative tail is reusable only while each
        // predicted ID agrees. A correction always replaces the suffix.
        if (common == n && n && next[n - 1].id < 0) --common;
        if (common < n || !n) {
            trim(common);
            if (n > common) append(prefix.data() + common, n - common);
        }

        std::ostringstream reply;
        reply << std::setprecision(10);
        const size_t start = n;
        // Only the unverified bonus position forks. The NUC never evaluates
        // both branches. The caller checks the full prefix before use.
        const int fork = k - 4;
        Guess alternate;
        for (int i = 0; i < k && n && n < capacity; ++i) {
            const Guess g = next[n - 1];
            check(g.id >= 0, "missing draft prediction");
            if (i) reply << ' ';
            reply << g.id << ' ' << g.probability;
            if (branch && i == fork && g.probability < .90 && g.runner_up > 0) {
                alternate = g;
            }
            // Keep the final prediction as a bonus. Only feed it into the
            // model when another prediction is requested or it is confirmed.
            if (llama_vocab_is_eog(vocab, g.id) || i + 1 == k || n + 1 == capacity) break;
            if (n == tokens.size() || tokens[n] != g.id || next[n].id < 0) {
                trim(n);
                auto id = g.id;
                append(&id, 1);
            }
            ++n;
        }
        if (alternate.second >= 0 && !llama_vocab_is_eog(vocab, alternate.second)) {
            const size_t cut = start + fork;
            trim(cut);
            auto id = alternate.second;
            reply << " | " << id << ' ' << alternate.runner_up;
            for (int i = 0; i < 3 && tokens.size() + 1 < capacity; ++i) {
                append(&id, 1);
                const Guess g = next.back();
                id = g.id;
                reply << ' ' << id << ' ' << g.probability;
                if (llama_vocab_is_eog(vocab, id)) break;
            }
        }
        std::cout << reply.str() << '\n' << std::flush;
        check(std::cout.good(), "write failed");
    }
};

int main(int argc, char **argv) try {
    check(argc >= 2 && argc <= 4, "usage: draft MODEL.gguf [metal|cpu|pieces] [context]");
    const std::string backend = argc >= 3 ? argv[2] : "metal";
    const bool dump = backend == "pieces" && argc == 3;
    check(dump || backend == "metal" || backend == "cpu", "unknown backend");
    const int limit = argc == 4 ? number(argv[3], 32768) : 8192;
    check(limit > 0, "empty context");

    llama_log_set([](ggml_log_level level, const char *text, void *) {
        if (level == GGML_LOG_LEVEL_ERROR || level == GGML_LOG_LEVEL_WARN)
            std::fputs(text, stderr);
    }, nullptr);
    if (!dump) ggml_backend_load_all_from_path("/opt/homebrew/opt/ggml/libexec");
    llama_backend_init();
    struct BackendCleanup { ~BackendCleanup() { llama_backend_free(); } } cleanup;
    const bool metal = backend == "metal" && ggml_backend_dev_by_type(GGML_BACKEND_DEVICE_TYPE_GPU);
    if (!dump) std::fprintf(stderr, "draft backend=%s context=%d\n", metal ? "metal" : "cpu", limit);
    auto mp = llama_model_default_params();
    mp.n_gpu_layers = metal ? -1 : 0;
    mp.vocab_only = dump;
    if (dump) mp.load_mode = LLAMA_LOAD_MODE_NONE;
    std::unique_ptr<llama_model, decltype(&llama_model_free)> model(
        llama_model_load_from_file(argv[1], mp), llama_model_free);
    check(model != nullptr, "cannot load draft model");
    const auto *vocab = llama_model_get_vocab(model.get());
    check(vocab && llama_vocab_n_tokens(vocab) > 0, "invalid vocabulary");
    if (dump) {
        pieces(vocab);
        return 0;
    }
    auto cp = llama_context_default_params();
    cp.n_ctx = limit;
    cp.n_batch = cp.n_ubatch = std::min(limit, 512);
    cp.n_threads = cp.n_threads_batch = 4;
    cp.offload_kqv = cp.op_offload = metal;
    std::unique_ptr<llama_context, decltype(&llama_free)> ctx(
        llama_init_from_model(model.get(), cp), llama_free);
    check(ctx != nullptr, "cannot initialize context");
    Draft draft(ctx.get(), vocab, limit);
    std::vector<llama_token> prefix;
    prefix.reserve(limit);
    std::string line, word;
    while (std::getline(std::cin, line)) {
        std::istringstream in(line);
        check(bool(in >> word), "missing K");
        const bool branch = word[0] == 'b';
        const int k = number(branch ? word.substr(1) : word, 12);
        check(!branch || k == 4 || k == 5 || k == 7, "invalid branch length");
        prefix.clear();
        while (in >> word) {
            check(prefix.size() < static_cast<size_t>(limit), "prefix too long");
            prefix.push_back(number(word, llama_vocab_n_tokens(vocab) - 1));
        }
        draft.request(prefix, k, branch);
    }
    check(std::cin.eof(), "read failed");
    return 0;
} catch (const std::exception &e) {
    std::fprintf(stderr, "draft: %s\n", e.what());
    return 1;
}
