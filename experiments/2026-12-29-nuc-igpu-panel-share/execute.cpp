// Exhaustive arithmetic and address check of the translated IGA output.
// This is a serial interpreter. It does not simulate dependencies or timing.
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
constexpr U rows=151936, panels=rows/16;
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

struct Run;
struct Program {
    const char *name;
    void (*execute)(Run &, U, U, U);
    U n,p,tight,joined;
};

struct Fixture {
    std::vector<U> weights=std::vector<U>(rows*320);
    std::array<U,32768> x;
    std::vector<U> scores=std::vector<U>(rows*4);
    void read(FILE *f) {
        require(std::fread(x.data(),4,x.size(),f)==x.size(),"input");
        require(std::fread(scores.data(),4,scores.size(),f)==scores.size(),"scores");
        for (U g=0;g<64;++g) for (U j=0;j<4;++j) {
            auto a=&x[(j*8192+g*96)/4];
            auto b=&x[(98304+g*512)/4];
            require(!std::memcmp(a,&x[(32768+g*384+j*96)/4],96),"interleaved");
            require(!std::memcmp(a,&x[(65536+j*8192+g*128)/4],72),"padded");
            require(!std::memcmp(a,b+j*16,64) && !std::memcmp(a+16,b+64+j*2,8),"dense");
        }
    }
};

struct Run {
    const Fixture &f;
    const Program &k;
    U first, slot, pos;
    U w=0, x=0, stores=0;
    U panel_mask=~0u;
    U xbytes() const { return !k.tight ? 96*k.n : k.n==1 ? 128 : k.n*64+32; }

    void load(U *dst, const U *h, U size) {
        for (U j=0;j<8;++j) require(j==2 || h[j]==0,"reserved header field");
        require(h[2]<(1u<<28),"offset");
        U va=h[2]*16;
        if (va<xbase) {
            U block=w/320, member=block%k.p, g=block/k.p, part=w%320;
            U offset=(first+member)*20480+g*320+part;
            if (k.joined) {
                require(k.p==1 && size==128 && w%128==0,"joined");
            } else {
                require(part%128==0 && size==std::min(128u,320-part),"weight size");
            }
            require(g<64 && offset+size<=rows*1280 && wbase+offset==va,"weight address");
            std::memcpy(dst,&f.weights[offset/4],size);
            w+=size;
        } else {
            U per=xbytes(), part=x%per, g=x/per;
            U stride=k.n==1 ? (k.tight ? 128 : 96) : (k.tight ? 512 : 384);
            U base=(k.tight?65536:0)+(k.n==1?pos*8192:32768);
            U offset=base+g*stride+part;
            U count=std::min(128u,per-part);
            if (k.tight && k.n>1) {
                if (part==k.n*64) { offset=base+g*stride+256; count=32; }
                else count=std::min(128u,k.n*64-part);
            } else if (!k.tight && k.n==1) {
                count=k.joined ? (x%192==0 ? 128 : 64) : (part==0 ? 64 : 32);
            }
            require(size==count && x+size<=64*per && offset+size<=131072 &&
                    xbase+offset==va,"input address");
            std::memcpy(dst,&f.x[offset/4],size);
            x+=size;
        }
    }

    void store(const U *r) {
        require(stores<k.p*k.n && w==20480*k.p && x==64*xbytes(),"footprint");
        U j=stores%k.n;
        for (U t=0;t<16;++t) {
            U row=(first+stores/k.n)*16+t;
            U va=ybase+((slot+j)<<20)+row*4;
            require(row<rows && slot+j<52 && pos+j<4 && r[t]==va,"store");
            U want=f.scores[(pos+j)*rows+row];
            if (r[t+16]!=want) {
                std::fprintf(stderr,"%s pos=%u row=%u got=%08x want=%08x\n",
                             k.name,pos+j,row,r[t+16],want);
                throw std::runtime_error("score bits");
            }
        }
        ++stores;
    }
};

#include "panels.inc"

int main(int argc, char **argv) try {
    require(argc==2,"usage: execute fixture");
    FILE *file=std::fopen(argv[1],"rb");
    require(file,"fixture");
    Fixture f;
    require(std::fread(f.weights.data(),4,f.weights.size(),file)==f.weights.size(),"weights");
    uint64_t scores=0, edges=0;
    U sets=0;
    while (std::fgetc(file)!=EOF) {
        require(std::fseek(file,-1,SEEK_CUR)==0,"seek");
        f.read(file);
        for (auto &k:cases) {
            U width=k.n, positions=width==1?4:1;
            for (U first=0;first<panels;first+=k.p) for (U pos=0;pos<positions;++pos) {
                U round=(first/k.p)%4;
                U slot=width==1 ? round*4+pos : 16+9*round+(width==2?0:width==3?2:5);
                Run run{f,k,first,slot,pos};
                k.execute(run,first/8,(first%8)/k.p,slot);
                require(run.stores==k.p*width,"missing outputs");
                scores+=run.stores*16;
            }
            Run end{f,k,panels-k.p,width==1?15:52-width,width==1?3u:0u};
            k.execute(end,~0u,~0u,~0u);
            require(end.stores==k.p*width,"upper bound");
            edges+=end.stores*16;
            std::printf("set=%u kernel=%s scores=%u edge=%u OK\n",
                        sets,k.name,rows*width*positions,end.stores*16);
            std::fflush(stdout);
        }
        ++sets;
    }
    require(!std::ferror(file) && sets>0,"read");
    std::fclose(file);
    std::printf("SHARE_OK sets=%u programs=%zu scores=%llu edge=%llu\n",sets,std::size(cases),
                (unsigned long long)scores,(unsigned long long)edges);
    return 0;
} catch (const std::exception &e) {
    std::fprintf(stderr,"CHECK FAILED: %s\n",e.what());
    return 1;
}
