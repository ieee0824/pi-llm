// Independent, seekable compression frames for the pinned GGUF.
// Codecs: 0 raw, 1 zstd, 2 byte planes + zstd, 3 rANS, 4/5 conditional rANS.
// No floating point math, training data or platform-specific CPU assumptions.
#include <zstd.h>
#include <algorithm>
#include <array>
#include <cstdint>
#include <cstring>
#include <limits>
#include <numeric>
#include <vector>

namespace {
using Byte = uint8_t;
using Bytes = std::vector<Byte>;
constexpr size_t Limit = 5u << 20;
constexpr size_t EncLimit = 2 * Limit + (1u << 20);
constexpr uint32_t Log = 12, Mass = 1u << Log, Low = 1u << 23;

void check(bool ok) {
    if (!ok)
        throw false;
}

enum Kind { GAP, F32, BF16, Q8, IQ4, Q4 };
enum Mode { RAW, ZSTD, PLANES, RANS, CENTER, BAND };

struct Layout {
    size_t size, header;
};
constexpr Layout Shapes[] = {{1, 1}, {4, 4}, {2, 2}, {34, 2}, {18, 2}, {144, 16}};
Layout validate(unsigned kind, unsigned mode, size_t n) {
    check(n && n <= Limit && kind <= Q4 && mode <= BAND);
    auto l = Shapes[kind];
    check(n % l.size == 0 && (mode < PLANES || kind != GAP) && (mode < RANS || kind >= Q8) &&
          (mode < CENTER || kind == Q4));
    return l;
}

void put32(Bytes &dest, uint32_t a) {
    for (unsigned j = 0; j < 4; j++)
        dest.push_back(Byte(a >> (8 * j)));
}

struct Input {
    const Byte *p, *end;
    size_t left() const { return size_t(end - p); }
    const Byte *take(size_t n) {
        check(n <= left());
        const Byte *r = p;
        p += n;
        return r;
    }
    uint32_t get32() {
        auto v = take(4);
        return uint32_t(v[0]) | uint32_t(v[1]) << 8 | uint32_t(v[2]) << 16 | uint32_t(v[3]) << 24;
    }
};

Bytes zpack(const Byte *data, size_t n) {
    Bytes out(ZSTD_compressBound(n));
    size_t z = ZSTD_compress(out.data(), out.size(), data, n, 3);
    check(!ZSTD_isError(z));
    out.resize(z);
    return out;
}

Bytes zunpack(const Byte *data, size_t n, size_t want) {
    check(n && want <= Limit && ZSTD_getFrameContentSize(data, n) == want);
    check(ZSTD_findFrameCompressedSize(data, n) == n);
    Bytes out(want);
    check(ZSTD_decompress(out.data(), out.size(), data, n) == want);
    return out;
}

// Collect each metadata byte into one contiguous plane. The packed
// weight codes, including unused bit patterns, remain in file order.
Bytes split(const Byte *s, size_t n, Layout l, bool full) {
    size_t blocks = n / l.size;
    Bytes out(full ? n : blocks * l.header);
    size_t at = l.header * blocks;
    for (size_t i = 0; i < blocks; i++, s += l.size) {
        for (size_t j = 0; j < l.header; j++)
            out[j * blocks + i] = s[j];
        if (full && l.size > l.header) {
            std::memcpy(out.data() + at, s + l.header, l.size - l.header);
            at += l.size - l.header;
        }
    }
    return out;
}
void merge(Byte *s, size_t n, Layout l, const Bytes &x) {
    const size_t blocks = n / l.size;
    size_t at = l.header * blocks;
    check(x.size() == n || x.size() == at);
    for (size_t i = 0; i < blocks; i++, s += l.size) {
        for (size_t j = 0; j < l.header; j++)
            s[j] = x[j * blocks + i];
        if (x.size() == n && l.size > l.header) {
            std::memcpy(s + l.header, x.data() + at, l.size - l.header);
            at += l.size - l.header;
        }
    }
}

// A nonnegative binary16 times 2^24 as an exact integer. Signed/nonfinite
// scales select the fallback distribution. All original bytes are kept.
uint64_t magnitude(const Byte *p) {
    unsigned h = p[0] | (p[1] << 8), e = h >> 10;
    if (e >= 31)
        return 0;
    return e == 0 ? h : uint64_t(1024 + (h & 1023)) << (e - 1);
}
unsigned context(const Byte *b, unsigned g, unsigned mode) {
    if (mode < CENTER)
        return 0;
    unsigned j = g & 3, a = b[4 + j], c = b[8 + j], t = b[12 + j];
    unsigned sc = g < 4 ? a & 63 : (t & 15) | ((a >> 2) & 48);
    unsigned m = g < 4 ? c & 63 : (t >> 4) | ((c >> 2) & 48);
    uint64_t step = magnitude(b) * sc, offset = magnitude(b + 2) * m;
    unsigned z = step ? unsigned(std::min<uint64_t>(31, (offset * 2 + step / 2) / step)) : 0;
    return mode == BAND ? z + 32 * (sc >> 4) : z;
}
struct Symbol {
    uint16_t start = 0, freq = 0;
};
struct Tables {
    unsigned contexts, alphabet;
    std::vector<Symbol> symbols;
    Bytes lookup;
    Tables(unsigned kind, unsigned mode)
        : contexts(mode == BAND     ? 128
                   : mode == CENTER ? 32
                                    : 1),
          alphabet(kind == Q8 ? 256 : 16), symbols(alphabet * contexts) {}
    unsigned key(unsigned ctx, unsigned code) const { return ctx * alphabet + code; }
    // Normalize nonempty symbols to positive frequencies. Largest
    // remainders break ties by symbol ID for deterministic results.
    void train(const std::vector<uint32_t> &counts, Bytes &out) {
        for (unsigned c = 0; c < contexts; c++) {
            unsigned used = 0, total = 0, allocated = 0;
            std::vector<std::pair<int64_t, unsigned>> residual;
            for (unsigned j = 0; j < alphabet; j++) {
                auto n = counts[key(c, j)];
                if (n) {
                    used++;
                    total += n;
                }
            }
            for (unsigned j = 0; j < alphabet; j++) {
                auto n = counts[key(c, j)];
                if (!n)
                    continue;
                uint64_t v = uint64_t(n) * (Mass - used);
                uint32_t w = 1 + v / total;
                symbols[key(c, j)].freq = w;
                allocated += w;
                residual.emplace_back(-int64_t(v % total), j);
            }
            if (!total) {
                symbols[key(c, 0)].freq = Mass;
                allocated = Mass;
            }
            std::sort(residual.begin(), residual.end());
            check(allocated <= Mass && Mass - allocated <= residual.size());
            for (unsigned j = 0; j < Mass - allocated; j++)
                symbols[key(c, residual[j].second)].freq++;
            unsigned start = 0;
            for (unsigned j = 0; j < alphabet; j++) {
                auto &s = symbols[key(c, j)];
                s.start = start;
                start += s.freq;
                out.push_back(s.freq & 255);
                out.push_back(s.freq >> 8);
            }
            check(start == Mass);
        }
    }
    void read(Input &src) {
        lookup.resize(contexts * Mass);
        for (unsigned c = 0; c < contexts; c++) {
            unsigned start = 0;
            for (unsigned j = 0; j < alphabet; j++) {
                const auto *p = src.take(2);
                unsigned freq = p[0] | (p[1] << 8);
                check(start + freq <= Mass);
                symbols[key(c, j)] = {uint16_t(start), uint16_t(freq)};
                std::fill_n(lookup.data() + c * Mass + start, freq, Byte(j));
                start += freq;
            }
            check(start == Mass);
        }
    }
};

// Visit the original weight bytes in either order. Even when alternating
// between contexts we only maintain one stream; data never leaves the host.
template <bool Reverse, typename F>
void visit(const Byte *s, size_t n, unsigned kind, unsigned mode, Layout l, F fn) {
    const size_t blocks = n / l.size;
    for (size_t k = 0; k < blocks; k++) {
        const size_t i = Reverse ? blocks - 1 - k : k;
        const Byte *b = s + i * l.size;
        const unsigned groups = kind == Q4 ? 4 : 1;
        const unsigned len = kind == IQ4 ? 16 : 32;
        for (unsigned k2 = 0; k2 < groups; k2++) {
            const unsigned g = Reverse ? groups - 1 - k2 : k2;
            unsigned a = context(b, 2 * g, mode);
            unsigned c = context(b, 2 * g + 1, mode);
            size_t start = i * l.size + l.header + len * g;
            for (unsigned j = 0; j < len; j++)
                fn(start + (Reverse ? len - 1 - j : j), a, c);
        }
    }
}

Bytes encode(unsigned kind, unsigned mode, const Byte *data, size_t n) {
    auto l = validate(kind, mode, n);
    if (mode == RAW)
        return Bytes(data, data + n);
    if (mode == ZSTD)
        return zpack(data, n);
    Bytes plane = split(data, n, l, mode == PLANES);
    auto meta = zpack(plane.data(), plane.size());
    if (mode == PLANES)
        return meta;
    Bytes out;
    put32(out, uint32_t(meta.size()));
    out.insert(out.end(), meta.begin(), meta.end());
    Tables table(kind, mode);
    std::vector<uint32_t> hist(table.symbols.size());
    visit<false>(data, n, kind, mode, l, [&](size_t j, unsigned a, unsigned c) {
        if (kind == Q8)
            hist[data[j]]++;
        else {
            hist[table.key(a, data[j] & 15)]++;
            hist[table.key(c, data[j] >> 4)]++;
        }
    });
    table.train(hist, out);
    const size_t base = out.size();
    out.reserve(base + n + 16);
    uint32_t state = Low;
    auto put = [&](unsigned key) {
        Symbol p = table.symbols[key];
        // All encoded symbols have positive counts. Keep the decoder
        // state in [2^23, 2^31) at symbol boundaries.
        const uint32_t limit = ((Low >> Log) << 8) * p.freq;
        while (state >= limit) {
            out.push_back(Byte(state));
            state >>= 8;
        }
        uint32_t q = state / p.freq;
        state = (q << Log) + (state - q * p.freq) + p.start;
    };
    visit<true>(data, n, kind, mode, l, [&](size_t j, unsigned a, unsigned c) {
        if (kind == Q8)
            put(data[j]);
        else {
            put(table.key(c, data[j] >> 4));
            put(table.key(a, data[j] & 15));
        }
    });
    // Store final state last, consume renormalization bytes backwards.
    put32(out, state);
    return out;
}

void decode(unsigned kind, unsigned mode, Input in, Byte *out, size_t n) {
    auto l = validate(kind, mode, n);
    if (mode == RAW) {
        check(in.left() == n);
        std::memcpy(out, in.p, n);
        return;
    }
    if (mode == ZSTD || mode == PLANES) {
        auto plain = zunpack(in.p, in.left(), n);
        if (mode == ZSTD)
            std::memcpy(out, plain.data(), n);
        else
            merge(out, n, l, plain);
        return;
    }
    auto h = in.get32();
    const Byte *m = in.take(h);
    merge(out, n, l, zunpack(m, h, n / l.size * l.header));
    Tables table(kind, mode);
    table.read(in);
    check(in.left() >= 4);
    Input tail{in.end - 4, in.end};
    uint32_t state = tail.get32();
    check(state >= Low && state < Low * 256u);
    in.end -= 4;
    auto get = [&](unsigned ctx) {
        unsigned slot = state & (Mass - 1);
        unsigned value = table.lookup[ctx * Mass + slot];
        auto sym = table.symbols[table.key(ctx, value)];
        state = sym.freq * (state >> Log) + (slot - sym.start);
        while (state < Low) {
            check(in.end > in.p);
            state = (state << 8) | *--in.end;
        }
        return value;
    };
    visit<false>(out, n, kind, mode, l, [&](size_t j, unsigned a, unsigned c) {
        if (kind == Q8)
            out[j] = Byte(get(0));
        else {
            unsigned lo = get(a);
            unsigned hi = get(c);
            out[j] = Byte(lo | (hi << 4));
        }
    });
    check(state == Low && in.left() == 0);
}
} // namespace

extern "C" size_t qpack(unsigned kind, unsigned mode, const Byte *s, size_t n, Byte *dst,
                        size_t cap) {
    try {
        check(s && dst);
        auto packed = encode(kind, mode, s, n);
        check(!packed.empty() && packed.size() <= cap && packed.size() <= EncLimit);
        std::memcpy(dst, packed.data(), packed.size());
        return packed.size();
    } catch (...) {
        return 0;
    }
}
extern "C" size_t qunpack(unsigned kind, unsigned mode, const Byte *s, size_t n, Byte *dst,
                          size_t want) {
    try {
        check(s && dst && n && n <= EncLimit);
        decode(kind, mode, {s, s + n}, dst, want);
        return want;
    } catch (...) {
        return 0;
    }
}
