// CPU reference for independently addressable 16-row QW41 C panels.
// Input is the code plane only. The original scale plane is used unchanged.
#include <algorithm>
#include <array>
#include <cstdint>
#include <cstring>
#include <iostream>
#include <numeric>
#include <stdexcept>
#include <vector>

using Byte = std::uint8_t;
using Bytes = std::vector<Byte>;
using Counts = std::array<std::uint64_t, 16>;
using Dictionary = std::array<Byte, 16>;
constexpr unsigned Panels = 151936 / 16;
constexpr unsigned N = 16 * 2048;
constexpr unsigned Group = 16 * 32;
constexpr unsigned Raw = N / 2;
constexpr unsigned Prefix = N * 3 / 8;
constexpr unsigned Scales = N / 32 * 4;
constexpr std::uint32_t Plain = 1u << 31;
static_assert(Panels * (Raw + Scales) == 194478080);
static_assert(Panels * Raw < Plain && Prefix % 64 == 0);

void require(bool ok, const char* what) {
    if (!ok) throw std::runtime_error(what);
}
std::size_t align64(std::size_t bytes) { return (bytes + 63) & ~std::size_t(63); }

struct Bits {
    // Writes are monotone into a zeroed byte buffer. All fields <= 4 bits.
    Bytes data;
    unsigned pos = 0;
    explicit Bits(unsigned maximum) : data(maximum) {}
    void put(unsigned v, unsigned width) {
        if (width == 0) return;
        require(width <= 4 && v < (1u << width) && pos + width <= data.size() * 8, "write range");
        data[pos / 8] |= Byte(v << (pos % 8));
        if (pos % 8 + width > 8) data[pos / 8 + 1] |= Byte(v >> (8 - pos % 8));
        pos += width;
    }
    unsigned bytes() const { return (pos + 7) / 8; }
};

struct Reader {
    const Byte* data;
    unsigned size, pos = 0;
    unsigned get(unsigned width) {
        if (width == 0) return 0;
        require(width <= 4 && pos + width <= size * 8, "truncated field");
        unsigned v = data[pos / 8] >> (pos % 8);
        if (pos % 8 + width > 8) v |= unsigned(data[pos / 8 + 1]) << (8 - pos % 8);
        pos += width;
        return v & ((1u << width) - 1);
    }
};

struct Field { unsigned prefix, extra, value; };
Field field(char kind, unsigned r) {
    if (kind == 'A') return r < 7 ? Field{r, 0, 0} : Field{7, 4, r};
    if (r < 4) return {r, 0, 0};
    if (r < 8) return {4 + (r - 4) / 2, 1, r & 1};
    return {6 + (r - 8) / 4, 2, r & 3};
}
unsigned rank_of(char kind, unsigned p, Reader& suffix) {
    if (kind == 'A') {
        if (p != 7) return p;
        const auto r = suffix.get(4);
        require(r >= 7, "noncanonical escape");
        return r;
    }
    if (p < 4) return p;
    if (p < 6) return 4 + 2 * (p - 4) + suffix.get(1);
    return 8 + 4 * (p - 6) + suffix.get(2);
}

struct Encoded {
    Bits head{Prefix}, tail{Raw};
    std::size_t groups = 0;
    unsigned size() const { return head.bytes() + tail.bytes(); }
};
Encoded encode(const Byte* src, char kind, const Dictionary& rank) {
    Encoded e;
    for (unsigned i = 0; i < N; i += Group) {
        auto start = e.tail.pos;
        for (unsigned j = i; j < i + Group; ++j) {
            auto f = field(kind, rank[(src[j / 2] >> (4 * (j % 2))) & 15]);
            e.head.put(f.prefix, 3);
            e.tail.put(f.value, f.extra);
        }
        auto extra = (e.tail.pos - start + 7) / 8;
        e.groups += std::min(align64(3 * Group / 8 + extra), std::size_t(Group / 2));
    }
    require(e.head.bytes() == Prefix, "prefix");
    return e;
}

void verify(const Byte* original, const Bytes& data, char kind, const Dictionary& dict,
            std::uint32_t slot, std::uint32_t bound) {
    auto start = slot & ~Plain;
    require((start | bound) % 64 == 0 && start < bound && bound <= data.size(), "panel range");
    auto length = bound - start;
    auto* p = data.data() + start;
    if ((slot & Plain) != 0) {
        require(length == Raw && std::memcmp(original, p, Raw) == 0, "plain mismatch");
        return;
    }
    require(length >= Prefix && length <= align64(Prefix + Raw), "panel length");
    Reader head{p, Prefix}, tail{p + Prefix, length - Prefix};
    std::array<Byte, Raw> decoded{};
    for (unsigned i = 0; i < N; ++i) {
        unsigned r = rank_of(kind, head.get(3), tail);
        decoded[i / 2] |= dict[r] << (4 * (i % 2));
    }
    require(std::memcmp(original, decoded.data(), Raw) == 0, "changed QW41 nibble");
    require(head.pos == 8 * Prefix && align64((tail.pos + 7) / 8) == tail.size, "unused line");
    while (tail.pos < tail.size * 8) require(tail.get(1) == 0, "nonzero padding");
}

struct Stats {
    std::uint64_t groups = 0, body = 0, bits = 0;
    unsigned count = 0, raw = 0;
    void add(const Encoded& e, std::size_t size, bool plain) {
        groups += e.groups;
        body += size;
        bits += e.head.pos + e.tail.pos;
        ++count;
        raw += plain;
    }
    std::uint64_t total() const {
        return body + count * Scales + align64((count + 1) * 4) + align64(16);
    }
    void print(char kind, const char* split) const {
        std::cout << "codec=" << kind << " split=" << split << " panels=" << count
                  << " raw=" << raw << " logical_code_bits=" << bits
                  << " aligned_codes=" << body << " scale_bytes=" << count * Scales
                  << " groups_no_index=" << groups + count * Scales
                  << " total=" << total() << " verified_bytes=" << count * Raw << '\n';
    }
};

void test() {
    Dictionary d;
    std::iota(d.begin(), d.end(), 0);
    std::array<Byte, Raw> data{};
    for (unsigned i = 0; i < Raw; ++i) data[i] = Byte(i);
    for (char kind : {'A', 'B'}) {
        auto e = encode(data.data(), kind, d);
        auto code = e.head.data;
        code.insert(code.end(), e.tail.data.begin(), e.tail.data.begin() + e.tail.bytes());
        code.resize(align64(code.size()));
        verify(data.data(), code, kind, d, 0, code.size());
        unsigned rejected = 0;
        for (unsigned stop : {0u, unsigned(code.size() - 64), unsigned(code.size() + 64)}) {
            try { verify(data.data(), code, kind, d, 0, stop); }
            catch (const std::runtime_error&) { ++rejected; }
        }
        code[0] ^= 1;
        try { verify(data.data(), code, kind, d, 0, code.size()); }
        catch (const std::runtime_error&) { ++rejected; }
        require(rejected == 4, "negative tests");
    }
    Byte invalid = 3;
    Reader r{&invalid, 1};
    try { (void)rank_of('A', 7, r); }
    catch (const std::runtime_error&) { return; }
    throw std::runtime_error("escape accepted");
}

int main(int argc, char** argv) try {
    test();
    if (argc == 2 && std::string(argv[1]) == "--test") {
        std::cout << "CODEC_TEST_OK\n";
        return 0;
    }
    require(argc == 1, "unexpected options");
    Bytes src(Panels * Raw);
    std::cin.read(reinterpret_cast<char*>(src.data()), src.size());
    require(std::cin && std::cin.peek() == std::char_traits<char>::eof(), "code plane size");
    std::array<Counts, 2> counts{};
    for (unsigned i = 0; i < Panels; ++i) {
        for (unsigned j = i * Raw; j < (i + 1) * Raw; ++j) {
            ++counts[i % 2][src[j] & 15];
            ++counts[i % 2][src[j] >> 4];
        }
    }
    Dictionary dict{}, rank{};
    std::iota(dict.begin(), dict.end(), 0);
    std::stable_sort(dict.begin(), dict.end(),
                     [&](Byte a, Byte b) { return counts[0][a] > counts[0][b]; });
    for (unsigned i = 0; i < 16; ++i) rank[dict[i]] = i;
    for (auto& c : counts) {
        std::cout << "bins";
        for (auto n : c) std::cout << " " << n;
        std::cout << '\n';
    }
    std::array<Stats, 2> full{};
    char chosen = 0;
    for (unsigned split = 0; split < 2; ++split) {
        std::array<Stats, 2> part{};
        for (unsigned j : {0u, 1u}) {
            char kind = 'A' + j;
            Bytes data;
            data.reserve(Panels / 2 * Raw);
            std::vector<std::uint32_t> offsets;
            for (unsigned i = split; i < Panels; i += 2) {
                auto* p = &src[i * Raw];
                auto e = encode(p, kind, rank);
                bool plain = align64(e.size()) >= Raw;
                Bytes candidate = e.head.data;
                candidate.insert(candidate.end(), e.tail.data.begin(), e.tail.data.begin() + e.tail.bytes());
                candidate.resize(align64(e.size()));
                offsets.push_back(static_cast<std::uint32_t>(data.size()) | (plain ? Plain : 0));
                if (plain) {
                    verify(p, candidate, kind, dict, 0, candidate.size());
                    data.insert(data.end(), p, p + Raw);
                } else {
                    data.insert(data.end(), candidate.begin(), candidate.end());
                }
                auto n = plain ? Raw : candidate.size();
                part[j].add(e, n, plain);
                full[j].add(e, n, plain);
            }
            offsets.push_back(data.size());
            for (unsigned i = 0; i < Panels / 2; ++i) {
                verify(&src[(2 * i + split) * Raw], data, kind, dict, offsets[i], offsets[i + 1] & ~Plain);
            }
            require(data.size() == part[j].body, "encoded length");
            part[j].print(kind, split ? "odd" : "even");
        }
        if (!split) {
            chosen = part[0].total() <= part[1].total() ? 'A' : 'B';
            std::cout << "chosen=" << chosen << '\n';
        }
    }
    for (unsigned j : {0u, 1u}) full[j].print('A' + j, "all");
    return 0;
} catch (const std::exception& e) {
    std::cerr << e.what() << '\n';
    return 1;
}
