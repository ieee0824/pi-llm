// Sequential reference for the Gen12LP subset in the disassembled test kernels.
// No approximation of scoreboard stalls, caches, power policy or GPU timing.
#include <algorithm>
#include <array>
#include <bit>
#include <cstdint>
#include <cstdio>
#include <cstring>
#include <stdexcept>
#include <vector>

using U = uint32_t;
using D = int32_t;
constexpr U rows = 151936, panels = rows/16;
constexpr U wbase=0x04000000, xbase=0x10800000, ybase=0x10a00000;

inline void require(bool ok, const char *error) {
    if (!ok) throw std::runtime_error(error);
}
inline D dot(U a, U b, bool unsign) {
    D sum=0;
    for (int j=0;j<4;++j) {
        D x=int8_t(a>>(8*j));
        D y=unsign?D(uint8_t(b>>(8*j))):D(int8_t(b>>(8*j)));
        sum+=x*y;
    }
    return sum;
}

struct Fixture {
    std::vector<U> weights = std::vector<U>(rows*320);
    std::array<U,16384> x;
    std::vector<U> scores = std::vector<U>(rows*4);
#ifdef CHECK_STRIPE
    std::vector<U> stripes = std::vector<U>(rows*320);
#endif
    void read_weights(FILE *file) {
        require(std::fread(weights.data(),4,weights.size(),file)==weights.size(),"weights");
#ifdef CHECK_STRIPE
        require(std::fread(stripes.data(),4,stripes.size(),file)==stripes.size(),"striped weights");
#endif
    }
    void read_inputs(FILE *file) {
        require(std::fread(x.data(),4,x.size(),file)==x.size(),"inputs");
        require(std::fread(scores.data(),4,scores.size(),file)==scores.size(),"CPU scores");
    }
};

struct Run {
    const Fixture &f;
    U panel, slot, pos, width;
    U w=0, x=0, stores=0;
    U panel_mask=~0u;
    bool sweep=false;
    // Expected footprints derived from the Rust layout, not the calculated
    // addresses. Every byte is read once, ordered by group, within a panel.
    void load(U *dst, const U *h, U size) {
        for (int j=0;j<8;++j) require(j==2 || h[j]==0,"reserved header field");
        require(h[2]<(1u<<28),"block offset");
        U va=h[2]*16;
        const U *p;
#ifdef CHECK_STRIPE
        if ((sweep || slot>=52) && va>=0x18000000u) {
            // Address from the independently specified 8-thread tile. Compare
            // with the canonical panel too, before the shader reads the data.
            U part=w%320;
            require(w+size<=20480 && (part==0 || part==128 || part==256) &&
                    size==(part==256 ? 64u : 128u),"stripe block");
            U src=panel & panel_mask;
            U off=((src/8)*64 + w/320)*2560 + part*8 + (src%8)*size;
            require(va==0x18000000u+off && off+size<=rows*1280 &&
                    va%size==0,"stripe footprint");
            p=&f.stripes[off/4];
            require(std::memcmp(p, &f.weights[(src*20480+w)/4], size)==0, "stripe copy");
            w+=size;
        } else
#endif
        if (va<xbase) {
            require(!sweep && slot<52,"unexpected canonical read");
            U offset=panel*20480+w;
            require(w+size<=20480 && va==wbase+offset,"weight footprint");
            w+=size;
            p=&f.weights[offset/4];
        } else {
            U rowbytes=96*width;
            U start=width==1 ? pos*8192 : 32768;
            U stride=width==1 ? 96 : 384;
            U offset=start+(x/rowbytes)*stride+(x%rowbytes);
            require(x%rowbytes+size<=rowbytes && x+size<=64*rowbytes &&
                    offset+size<=65536 && va==xbase+offset,"activation footprint");
            x+=size;
            p=&f.x[offset/4];
        }
        std::memcpy(dst,p,size);
    }
    void store(const U *r) {
        require(stores<width,"extra store");
        for (U j=0;j<16;++j) {
            U row=panel*16+j;
            U va=ybase+((slot+stores)<<20)+row*4;
            require(r[j]==va,"score address");
            U want=f.scores[(pos+stores)*rows+(panel & panel_mask)*16+j];
            if (r[j+16]!=want) {
                std::fprintf(stderr,"width=%u column=%u row=%u got=%08x want=%08x\n",
                             width,pos+stores,row,r[j+16],want);
                throw std::runtime_error("score bits");
            }
        }
        ++stores;
    }
    void finish() {
        require(w==20480 && x==64*96*width && stores==width,"incomplete panel");
    }
};

// Generated code only comes from the fixed programs, never a model blob.
#include "disassembled.inc"
#ifdef CHECK_SWEEP
#include "sweep.inc"
void check_sweep(const Fixture &data, U set, U count) {
    constexpr U limits[]={16,64,128,256,512,1024,4096,0};
    for (U kind=0;kind<8;++kind) {
        for (U pos=0;pos<count;++pos) {
            for (U panel=0;panel<panels;++panel) {
                Run run{data,panel,4*kind+pos,pos,1};
                run.sweep=true;
                run.panel_mask=limits[kind]-1;
                sweep(run,panel/8,panel%8,run.slot);
                run.finish();
            }
        }
        std::printf("set=%u panels=%u scores=%u bits=ok loads=ok stores=ok\n",
                    set,limits[kind] ? limits[kind] : panels,count*rows);
    }
    if (count==4) {
        Run edge{data,panels-1,31,3,1};
        edge.sweep=true;
        sweep(edge,~0u,~0u,~0u);
        edge.finish();
    }
}
#endif
#ifdef CHECK_STRIPE
#include "stripe.inc"
void check_stripe(const Fixture &data, U set, U count) {
    for (U pos=0;pos<count;++pos) {
        for (U panel=0;panel<panels;++panel) {
            Run run{data,panel,52+pos,pos,1};
            striped(run,panel/8,panel%8,52+pos);
            run.finish();
        }
    }
    if (count==4) {
        Run edge{data,panels-1,55,3,1};
        striped(edge,~0u,~0u,~0u);
        edge.finish();
    }
    std::printf("set=%u stripe rows=%u bits=ok layout=ok loads=ok stores=ok clamp=%s\n",
                set,rows*count,count==4?"ok":"skip");
}
#endif

using Shader=void(*)(Run&,U,U,U);
void evaluate(const Fixture &data, Shader shader, U width, bool shared, U set) {
    U positions=width==1?4:1;
    for (U first=0;first<positions;++first) {
        for (U panel=0;panel<panels;++panel) {
            U round=panel%4;
            U offset=width==1?4*round+first:16+9*round+(width==2?0:width==3?2:5);
            Run run{data,panel,offset,first,width};
            shader(run,panel/8,panel%8,offset);
            run.finish();
        }
    }
    // A deliberately oversized dispatch and record are clamped to the
    // last legal work items, not the guard pages. The solo kernel masks
    // its slot to five bits instead of saturating it.
    Run edge{data,panels-1,width==1?31u:52-width,width==1?3u:0u,width};
    shader(edge,~0u,~0u,~0u);
    edge.finish();
    std::printf("set=%u n=%u shared=%u rows=%u bits=ok loads=ok stores=ok clamp=ok\n",
                set,width,unsigned(shared),rows*positions*width);
}

int main(int argc, char **argv) {
#ifdef CHECK_STRIPE
    bool corpus = argc==3 && std::strcmp(argv[2],"--corpus")==0;
#else
    constexpr bool corpus = false;
#endif
    if (argc!=2 && !corpus) return 2;
    auto *file=std::fopen(argv[1],"rb");
    if (!file) return 2;
    Fixture f;
    f.read_weights(file);
    for (U set=0;set<(corpus?180u:2u);++set) {
        f.read_inputs(file);
#ifdef CHECK_STRIPE
        U count=corpus && set==179 ? 3 : 4;
#ifdef CHECK_SWEEP
        check_sweep(f,set,count);
#endif
        check_stripe(f,set,count);
        if (corpus) {
            evaluate(f,batch2,2,true,set);
            evaluate(f,batch3,3,true,set);
            if (count==4) evaluate(f,batch4,4,true,set);
            std::fflush(stdout);
            continue;
        }
#endif
        evaluate(f,solo,1,false,set);
        evaluate(f,batch2,2,true,set);
        evaluate(f,repeat2,2,false,set);
        evaluate(f,batch3,3,true,set);
        evaluate(f,repeat3,3,false,set);
        evaluate(f,batch4,4,true,set);
        evaluate(f,repeat4,4,false,set);
    }
    require(std::fgetc(file)==EOF && !std::ferror(file),"trailing bytes");
    std::fclose(file);
}
