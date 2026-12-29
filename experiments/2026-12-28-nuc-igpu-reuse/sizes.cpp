// Size screen, not a runtime decoder. Read the verified QW41 C head on stdin.
// No lossy reduction of the scale fields and no uncharged exception tables.
#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <stdexcept>
#include <vector>
#include <zstd.h>

using U8 = uint8_t;
using Block = std::array<U8,16>;
constexpr size_t rows = 151936, groups = 64, blocks = rows*groups;
constexpr size_t panel = 16*groups*20, panels = rows/16, total = panel*panels;
constexpr size_t index_bytes = ((panels*4+63)/64)*64;

size_t align64(size_t n) {return ((n+63)/64)*64;}

template <size_t N>
double entropy(const std::array<size_t,N> &freq, size_t n) {
    double h = 0;
    for (auto count: freq) {
        if (!count) continue;
        double p = double(count)/n;
        h -= p*std::log2(p);
    }
    return h;
}

void show(const char *method, size_t n) {
    std::printf("%-22s %zu bytes %+.4f%% vs full\n", method, n, (double(n)/total-1)*100);
}

size_t zbytes(const U8 *src, size_t n) {
    std::vector<U8> temp(ZSTD_compressBound(n)), dst(n);
    size_t z = ZSTD_compress(temp.data(),temp.size(),src,n,3);
    if (ZSTD_isError(z) || ZSTD_decompress(dst.data(),n,temp.data(),z)!=n ||
        std::memcmp(dst.data(),src,n)!=0) throw std::runtime_error("zstd roundtrip");
    return z;
}

int main() {
    std::vector<U8> raw(total);
    if (std::fread(raw.data(),1,total,stdin)!=total || std::getc(stdin)!=EOF) return 2;
    std::printf("QW41 C rows=%zu panels=%zu bytes=%zu zstd=%s\n",rows,panels,total,ZSTD_versionString());
    std::vector<Block> codes(blocks);
    std::vector<uint32_t> scales(blocks);
    std::vector<size_t> ids(rows);
    std::vector<U8> line(panel);
    std::array<size_t,16> hist{};
    std::array<std::array<size_t,256>,4> f{};
    size_t zero_blocks=0, zero_rows=0, outliers=0, escapes=0;
    size_t sparse=index_bytes, adaptive=index_bytes, zpanels=index_bytes;
    for (size_t p=0; p<panels; ++p) {
        size_t bits=0;
        bool allzero[16];
        std::fill_n(allzero,16,true);
        for (size_t g=0; g<groups; ++g) {
            size_t num=0;
            for (size_t r=0; r<16; ++r) {
                size_t row=p*16+r, i=row*groups+g;
                ids[row]=row;
                auto &b = codes[i];
                for (size_t k=0; k<4; ++k) {
                    const U8 *a = &raw[(p*groups+g)*256+k*64+r*4];
                    std::memcpy(&b[k*4],a,4);
                    // Same 16-row nibble arrangement as panel::pack_rows.
                    size_t off=g*320+k*64+r*4;
                    for (size_t j=0; j<2; ++j) {
                        line[off+j*2]=(a[j]&15)|(a[j+2]<<4);
                        line[off+j*2+1]=(a[j]>>4)|(a[j+2]&0xf0);
                    }
                }
                const U8 *s = &raw[blocks*16+i*4];
                std::memcpy(&scales[i],s,4);
                std::memcpy(&line[g*320+256+r*4],s,4);
                for (size_t k=0; k<4; ++k) ++f[k][s[k]];
                bool zero=true;
                for (U8 v: b) {
                    for (int sh: {0,4}) {
                        int q=(v>>sh)&15;
                        ++hist[q];
                        // Three low bits plus a correction for the eight outer symbols.
                        int pred=4+((q+4)&7);
                        bool rare=q!=pred;
                        if ((pred^(int(rare)<<3))!=q) return 3;
                        num+=rare;
                        zero&=q==8;
                    }
                }
                zero |= (scales[i]&0x7fffffffu)==0;
                zero_blocks+=zero;
                allzero[r]&=zero;
            }
            outliers+=num;
            // 512 symbols, 10-bit count (including 512), 9-bit indices.
            bits+=512*3+10+num*9;
        }
        zero_rows+=std::count(allzero,allzero+16,true);
        size_t z=align64((bits+7)/8+4096);  // exact FP32 scales
        sparse+=z;
        adaptive+=std::min(z,panel);
        escapes+=z<panel;
        zpanels+=std::min(align64(zbytes(line.data(),panel)),panel);
    }
    std::printf("nibbles");
    for (auto n:hist) std::printf(" %zu",n);
    std::printf("\nzeros blocks=%zu/%zu rows=%zu/%zu outliers=%zu/%zu fit=%zu/%zu\n",
                zero_blocks,blocks,zero_rows,rows,outliers,32*blocks,escapes,panels);
    double h=entropy(hist,32*blocks), hscale=0;
    std::printf("nibble_H=%.6f scale_bytes_H=",h);
    for (auto &freq:f) {
        double e=entropy(freq,blocks); hscale+=e;
        std::printf(" %.6f",e);
    }
    std::printf("\n");
    show("marginal_model_only",size_t(std::ceil(blocks*(32*h+hscale)/8)));
    show("3bit+outliers",sparse);
    show("3bit+raw_fallback",adaptive);
    show("zstd_raw_whole",zbytes(raw.data(),total));
    show("zstd_panel_fallback",zpanels);

    auto row_cmp=[&](size_t a,size_t b){
        int c=std::memcmp(&codes[groups*a], &codes[groups*b], groups*16);
        if (c) return c;
        return std::memcmp(&scales[groups*a], &scales[groups*b], groups*4);
    };
    std::sort(ids.begin(),ids.end(),[&](auto a,auto b){return row_cmp(a,b)<0;});
    size_t unique=1;
    for (size_t k=1;k<rows;++k) unique+=row_cmp(ids[k-1],ids[k])!=0;
    std::printf("unique_rows=%zu/%zu\n",unique,rows);
    show("row_index32",unique*1280+4*rows);
    std::vector<size_t> first(rows);
    size_t largest=0, group_count=0;
    for (size_t i=0,j;i<rows;i=j) {
        for (j=i+1;j<rows && !row_cmp(ids[i],ids[j]);++j) {}
        auto lo=*std::min_element(ids.begin()+i,ids.begin()+j);
        auto hi=*std::max_element(ids.begin()+i,ids.begin()+j);
        if (j-i>1) ++group_count;
        if (j-i>=16) std::printf("duplicate_group count=%zu first=%zu last=%zu\n",j-i,lo,hi);
        for (size_t x=i;x<j;++x) first[ids[x]]=lo;
        largest=std::max(largest,j-i);
    }
    size_t runs=0, longest=0, full_panels=0, tail=0;
    for(size_t i=0,j;i<rows;i=j) {
        for(j=i+1;j<rows && first[j]==first[i];++j) {}
        if(j-i>=2) ++runs;
        if(j-i>=16) std::printf("run start=%zu length=%zu maps_to=%zu\n",i,j-i,first[i]);
        longest=std::max(longest,j-i);
    }
    for(size_t p=0;p<panels;++p) {
        bool all=true;
        for(size_t r=16*p;r<16*p+16;++r) all&=first[r]<16*p;
        full_panels+=all;
    }
    for(size_t i=rows;i && first[i-1]<i-1;--i) ++tail;
    std::printf("duplicate_groups=%zu largest=%zu runs=%zu longest=%zu redundant_panels=%zu tail=%zu\n",
                group_count,largest,runs,longest,full_panels,tail);

    // Keep the most frequent 65536 symbols or fewer. The optimistic size
    // ignores per-panel rounding, but includes flags, IDs, dictionary, offsets.
    std::sort(codes.begin(),codes.end(),[](auto &a,auto &b){
        return std::memcmp(a.data(),b.data(),16)<0;
    });
    std::vector<size_t> counts;
    size_t distinct=0;
    for (size_t i=0,j;i<blocks;i=j) {
        for (j=i+1;j<blocks && codes[i]==codes[j];++j) {}
        ++distinct;
        if (j-i>=2) counts.push_back(j-i);
    }
    std::sort(counts.rbegin(),counts.rend());
    size_t d=std::min<size_t>(65536,counts.size()), hits=0;
    for (size_t i=0;i<d;++i) hits+=counts[i];
    std::printf("unique_16B=%zu/%zu dictionary=%zu hits=%zu\n",distinct,blocks,d,hits);
    show("dictionary_optimistic",index_bytes+16*d+blocks/8+2*hits+16*(blocks-hits)+4*blocks);
    std::sort(scales.begin(),scales.end());
    size_t different=std::unique(scales.begin(),scales.end())-scales.begin();
    std::printf("scale_distinct=%zu/%zu\n",different,blocks);
}
