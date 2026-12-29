// A reversible representation of the scale and minimum fields. It does
// not change the context, code stream or original bytes of the weights.
struct Headers {
    unsigned kind, mode, slots;
    Stat half, sc, minimum;
    Headers(unsigned kind, unsigned mode)
        : kind(kind), mode(mode), slots(kind == Q4 ? 4 : 2), half(slots, 256), sc(1, 64),
          minimum(mode == 1 ? 1 : 16, 64) {
        check(mode >= 1 && mode <= 3 && (kind == Q4 || mode == 1));
    }
    unsigned group(const Byte *b, unsigned s) const {
        if (mode == 1)
            return 0;
        if (mode == 2)
            return s >> 2;
        const uint64_t d = magnitude(b), dm = magnitude(b + 2);
        const uint64_t z = dm ? (15 * s * d + dm) / (2 * dm) : 0;
        return unsigned(std::min<uint64_t>(15, z >> 2));
    }
    static std::pair<unsigned, unsigned> pair(const Byte *b, unsigned i) {
        const unsigned k = i & 3;
        const unsigned a = b[4 + k], m = b[8 + k], t = b[12 + k];
        if (i < 4)
            return {a & 63, m & 63};
        return {(t & 15) | ((a >> 6) << 4), (t >> 4) | ((m >> 6) << 4)};
    }
    Bytes compress(const Byte *data, size_t n, Layout l) {
        Writer w;
        for (size_t i = 0; i < n; i += l.size) {
            auto *b = data + i;
            for (unsigned j = 0; j < slots; j++)
                half.add(j, b[j]);
            if (kind == Q4)
                for (unsigned g = 0; g < 8; g++) {
                    auto [s, m] = pair(b, g);
                    sc.add(0, s);
                    minimum.add(group(b, s), m);
                }
        }
        half.train(half.counts, w.out);
        if (kind == Q4) {
            sc.train(sc.counts, w.out);
            minimum.train(minimum.counts, w.out);
        }
        for (size_t i = n; i; i -= l.size) {
            auto *b = data + i - l.size;
            if (kind == Q4)
                for (int g = 7; g >= 0; g--) {
                    auto [s, m] = pair(b, g);
                    w.put(minimum.at(group(b, s), m));
                    w.put(sc.at(0, s));
                }
            for (int j = int(slots) - 1; j >= 0; j--)
                w.put(half.at(j, b[j]));
        }
        put32(w.out, w.x);
        return w.out;
    }
    void restore(Byte *data, size_t n, Layout l, Input packed) {
        half.read(packed);
        if (kind == Q4) {
            sc.read(packed);
            minimum.read(packed);
        }
        Reader r(packed);
        for (size_t i = 0; i < n; i += l.size) {
            auto *b = data + i;
            for (unsigned j = 0; j < slots; j++)
                b[j] = Byte(r.get(half, j));
            if (kind == Q4)
                for (unsigned g = 0; g < 8; g++) {
                    const auto s = r.get(sc, 0);
                    const auto m = r.get(minimum, group(b, s));
                    if (g < 4) {
                        b[4 + g] = Byte(s);
                        b[8 + g] = Byte(m);
                    } else {
                        b[g] |= Byte((s >> 4) << 6);
                        b[4 + g] |= Byte((m >> 4) << 6);
                        b[8 + g] = Byte((s & 15) | ((m & 15) << 4));
                    }
                }
        }
        check(r.x == Low && r.in.left() == 0);
    }
};
