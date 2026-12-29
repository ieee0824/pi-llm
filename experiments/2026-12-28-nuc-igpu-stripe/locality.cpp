// Weight demand only. An LRU sensitivity sweep, not a hardware TLB model.
#include <algorithm>
#include <array>
#include <cstdio>
#include <list>
#include <stdexcept>
#include <vector>

namespace {
constexpr int panels = 151936 / 16, groups = 64, page = 4096;
constexpr int size = panels * groups * 320;
constexpr int span[] = {128, 128, 64};
constexpr const char *layout[] = {"panel", "tile", "stripe"};
constexpr const char *order[] = {"together", "skew", "serial"};
constexpr int capacities[] = {16, 64, 128, 512};

void require(bool valid) {
    if (!valid) throw std::runtime_error("bad trace");
}

int address(int variant, int p, int g, int k) {
    if (variant == 0) return (p*64+g)*320 + 128*k;
    int base = ((p/8)*64+g)*2560;
    if (variant == 1) return base + (p%8)*320 + 128*k;
    return base + k*1024 + (p%8)*span[k];
}

void coverage(int v) {
    std::vector<bool> seen(size/64);
    int across128 = 0, acrossPage = 0, requests = 0, waves = 0;
    int lo = 100, hi = 0, sum = 0;
    for (int p = 0; p < panels; p += 8) {
        for (int g = 0; g < groups; ++g) {
            std::array<int, 48> pages{};
            int count = 0;
            for (int k = 0; k < 3; ++k) {
                for (int i = 0; i < 8; ++i) {
                    int a = address(v, p+i, g, k), b = a+span[k]-1;
                    require(a%64==0 && a>=0 && b<size);
                    for (int j=a; j<=b; j+=64) {
                        require(!seen[j/64]);
                        seen[j/64] = true;
                    }
                    across128 += a/128 != b/128;
                    acrossPage += a/page != b/page;
                    for (int j=a/page; j<=b/page; ++j) pages[count++] = j;
                    ++requests;
                }
            }
            std::sort(pages.begin(),pages.begin()+count);
            int n = int(std::unique(pages.begin(),pages.begin()+count)-pages.begin());
            lo=std::min(lo,n); hi=std::max(hi,n); sum+=n; ++waves;
        }
    }
    require(std::find(seen.begin(),seen.end(),false)==seen.end());
    std::printf("%s bytes=%d unique64=%zu pages=%d group_pages=%.4f[%d,%d] "
                "sends=%d across128=%d across4k=%d\n", layout[v],size,seen.size(),
                size/page,double(sum)/waves,lo,hi,requests,across128,acrossPage);
}

struct Cache {
    using Queue = std::list<int>;
    Queue q;
    std::vector<Queue::iterator> at;
    int faults = 0;
    Cache() : at(size/page, q.end()) {}
    void touch(int p, int capacity) {
        auto &it=at[p];
        if (it!=q.end()) {
            q.splice(q.begin(),q,it);
            return;
        }
        ++faults;
        if (int(q.size())==capacity) {
            at[q.back()]=q.end();
            q.pop_back();
        }
        q.push_front(p);
        it=q.begin();
    }
};

void trace(int variant, int concurrency, int mode) {
    std::array<Cache,4> lru;
    int queries=0;
    auto request=[&](int p,int g,int k) {
        int a=address(variant,p,g,k);
        for(int j=a/page;j<=(a+span[k]-1)/page;++j) {
            for(int c=0;c<4;++c) lru[c].touch(j,capacities[c]);
            ++queries;
        }
    };
    for (int begin=0;begin<panels;begin+=concurrency) {
        int end=std::min(panels,begin+concurrency);
        if (mode==2) {
            for (int p=begin;p<end;++p)
                for (int g=0;g<groups;++g)
                    for (int k=0;k<3;++k) request(p,g,k);
        } else {
            for (int t=0;t<groups+(mode==1?7:0);++t)
                for (int k=0;k<3;++k)
                    for (int p=begin;p<end;++p) {
                        int g=t-(mode==1?p%8:0);
                        if (0<=g && g<groups) request(p,g,k);
                    }
        }
    }
    std::printf("%s threads=%d order=%s pages_requested=%d",layout[variant],
                concurrency,order[mode],queries);
    for (int c=0;c<4;++c) {
        require(lru[c].faults>=size/page && (!c || lru[c].faults<=lru[c-1].faults));
        std::printf(" lru%d=%d",capacities[c],lru[c].faults);
    }
    std::puts("");
}
}

int main() {
    for (int v=0;v<3;++v) coverage(v);
    for (int n : {8,112,336})
        for (int m=0;m<3;++m)
            for (int v=0;v<3;++v) trace(v,n,m);
}
