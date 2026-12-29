// An offline extension to the first lossless experiment. Files produced by
// archive.py and the older decoder are independent of this experiment.
#include "../2026-12-29-nuc-qwen4-lossless/codec.cpp"

namespace {
struct Stat : Tables {
    std::vector<uint32_t> counts;
    Stat(unsigned rows, unsigned cols) : Tables(IQ4, RANS), counts(rows * cols) {
        contexts = rows;
        alphabet = cols;
        symbols.resize(rows * cols);
    }
    void add(unsigned row, unsigned code) { counts[key(row, code)]++; }
    Symbol at(unsigned row, unsigned code) const { return symbols[key(row, code)]; }
};

struct Writer {
    uint32_t x = Low;
    Bytes out;
    void put(Symbol s) {
        check(s.freq > 0);
        const uint32_t limit = ((Low >> Log) << 8) * s.freq;
        while (x >= limit) {
            out.push_back(Byte(x));
            x >>= 8;
        }
        const uint32_t q = x / s.freq;
        x = (q << Log) + (x - q * s.freq) + s.start;
    }
};

struct Reader {
    uint32_t x;
    Input in;
    explicit Reader(Input src) : in(src) {
        check(in.left() >= 4);
        Input tail{in.end - 4, in.end};
        in.end -= 4;
        x = tail.get32();
        check(x >= Low && x < Low * 256u);
    }
    unsigned get(const Stat &t, unsigned row) {
        const unsigned j = x & (Mass - 1);
        const unsigned v = t.lookup[row * Mass + j];
        const auto s = t.at(row, v);
        x = (x >> Log) * s.freq + (j - s.start);
        while (x < Low) {
            check(in.end > in.p);
            x = (x << 8) | *--in.end;
        }
        return v;
    }
};

#include "headers.inc"

// Each group is 32 codes. Q4_K packs groups (0,1), (2,3), ...,
// IQ4_NL packs two halves of one group and Q8_0 has plain bytes.
struct Group {
    unsigned kind, number;
    unsigned byte(unsigned i) const {
        if (kind == Q4)
            return 16 + 32 * (number >> 1) + i;
        return 2 + (kind == IQ4 ? i % 16 : i);
    }
    unsigned shift(unsigned i) const { return kind == Q4 ? 4 * (number & 1) : 4 * (i / 16); }
    unsigned get(const Byte *b, unsigned i) const {
        unsigned v = b[byte(i)];
        return kind == Q8 ? v : (v >> shift(i)) & 15;
    }
    void set(Byte *b, unsigned i, unsigned value) const {
        auto &p = b[byte(i)];
        if (kind == Q8 || !shift(i))
            p = Byte(value);
        else
            p |= Byte(value << 4);
    }
    unsigned edge(unsigned v) const {
        if (kind == Q8)
            return v == 127 ? 1 : v == 129 ? 2 : 0;
        return v == 0 ? 1 : v == 15 ? 2 : 0;
    }
    unsigned endpoint(unsigned tag) const {
        if (kind == Q8)
            return tag == 1 ? 127 : 129;
        return tag == 1 ? 0 : 15;
    }
};

unsigned phase(unsigned j) {
    return j < 16 ? 0 : j < 24 ? 1 : j < 28 ? 2 : j < 30 ? 3 : j == 30 ? 4 : 5;
}
struct Model {
    const unsigned kind, variant;
    Stat flags, body;
    Model(unsigned kind, unsigned variant)
        : kind(kind), variant(variant), flags((kind == Q4 ? 16 : 1) * (variant == 0   ? 1
                                                                       : variant == 1 ? 4
                                                                                      : 24),
                                              3),
          body(kind == Q4 ? 128 : 1, kind == Q8 ? 256 : 16) {}
    unsigned ctx(unsigned code, unsigned seen, unsigned i) const {
        unsigned row = ((code & 31) >> 2) + 8 * (code >> 6);
        if (variant == 0)
            return row;
        row = row * 4 + seen;
        return variant == 1 ? row : row * 6 + phase(i);
    }
    template <bool Encoding> void group(const Byte *block, unsigned g, Writer &w) {
        Group map{kind, g};
        const unsigned band = kind == Q4 ? context(block, g, BAND) : 0;
        unsigned seen = 0;
        std::array<unsigned, 32> rows{};
        for (unsigned i = 0; i < 32; i++) {
            const unsigned v = map.get(block, i), tag = map.edge(v);
            const unsigned row = ctx(band, seen, i);
            if constexpr (Encoding)
                rows[i] = row;
            else {
                flags.add(row, tag);
                if (!tag)
                    body.add(band, v);
            }
            seen |= tag;
        }
        if constexpr (Encoding) {
            for (int i = 31; i >= 0; i--) {
                const unsigned v = map.get(block, i), tag = map.edge(v);
                if (!tag)
                    w.put(body.at(band, v));
                w.put(flags.at(rows[i], tag));
            }
        }
    }
    void restore(Byte *block, unsigned g, Reader &r) const {
        Group map{kind, g};
        const unsigned band = kind == Q4 ? context(block, g, BAND) : 0;
        unsigned seen = 0;
        for (unsigned i = 0; i < 32; i++) {
            unsigned tag = r.get(flags, ctx(band, seen, i));
            const unsigned v = tag ? map.endpoint(tag) : r.get(body, band);
            check(map.edge(v) == tag);
            map.set(block, i, v);
            seen |= tag;
        }
    }
};

Bytes edge_encode(unsigned kind, unsigned variant, const Byte *s, size_t n) {
    check(kind >= Q8 && kind <= Q4 && variant <= 5);
    auto l = validate(kind, RANS, n);
    Bytes compressed;
    if (variant > 2)
        compressed = Headers(kind, variant - 2).compress(s, n, l);
    else {
        auto meta = split(s, n, l, false);
        compressed = zpack(meta.data(), meta.size());
    }
    Model model(kind, std::min(2u, variant));
    Writer w;
    put32(w.out, uint32_t(compressed.size()));
    w.out.insert(w.out.end(), compressed.begin(), compressed.end());
    w.out.reserve(w.out.size() + n);
    const unsigned groups = kind == Q4 ? 8 : 1;
    for (size_t i = 0; i < n; i += l.size)
        for (unsigned g = 0; g < groups; g++)
            model.group<false>(s + i, g, w);
    model.flags.train(model.flags.counts, w.out);
    model.body.train(model.body.counts, w.out);
    for (size_t i = n; i; i -= l.size)
        for (unsigned g = groups; g; g--)
            model.group<true>(s + i - l.size, g - 1, w);
    put32(w.out, w.x);
    return w.out;
}
void edge_decode(unsigned kind, unsigned variant, Input in, Byte *s, size_t n) {
    check(kind >= Q8 && kind <= Q4 && variant <= 5);
    auto l = validate(kind, RANS, n);
    auto h = in.get32();
    const auto *p = in.take(h);
    if (variant > 2)
        Headers(kind, variant - 2).restore(s, n, l, {p, p + h});
    else
        merge(s, n, l, zunpack(p, h, n / l.size * l.header));
    Model model(kind, std::min(2u, variant));
    model.flags.read(in);
    model.body.read(in);
    Reader reader(in);
    for (size_t i = 0; i < n; i += l.size)
        for (unsigned g = 0; g < (kind == Q4 ? 8u : 1u); g++)
            model.restore(s + i, g, reader);
    check(reader.x == Low && reader.in.left() == 0);
}
} // namespace

extern "C" size_t encode_edges(unsigned kind, unsigned variant, const Byte *s, size_t n, Byte *dst,
                               size_t cap) {
    try {
        check(s && dst);
        auto packed = edge_encode(kind, variant, s, n);
        check(packed.size() <= cap && packed.size() <= EncLimit);
        std::memcpy(dst, packed.data(), packed.size());
        return packed.size();
    } catch (...) {
        return 0;
    }
}
extern "C" size_t decode_edges(unsigned kind, unsigned variant, const Byte *s, size_t n, Byte *dst,
                               size_t want) {
    try {
        check(s && dst && n && n <= EncLimit);
        edge_decode(kind, variant, {s, s + n}, dst, want);
        return want;
    } catch (...) {
        return 0;
    }
}
