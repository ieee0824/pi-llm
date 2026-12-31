// Same C++ comparator signatures and input order as the pinned GGML CPU.
#include <algorithm>
#include <cstdio>
#include <numeric>
struct Desc {
    const float *p;
    bool operator()(int a,int b) const {return p[a]>p[b];}
};
int main(){
    float p[1024];
    int n, ids[1024];
    while(std::fread(&n,4,1,stdin)) {
        if(n<256 || n>1024 || std::fread(p,4,n,stdin)!=size_t(n)) return 1;
        std::iota(ids,ids+n,0);
        if(n==256) std::sort(ids,ids+n,Desc{p});
        else {
            std::partial_sort(ids,ids+512,ids+n,Desc{p});
            std::sort(ids,ids+512);
        }
        std::fwrite(ids,4,n==256?8:512,stdout);
    }
}
