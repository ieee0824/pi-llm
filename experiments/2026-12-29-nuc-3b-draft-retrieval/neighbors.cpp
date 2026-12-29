// Offline search, macOS. Train on keys only. The query file does not contain
// the answer token. Query rows never contribute to normalization or PCA.
#include <Accelerate/Accelerate.h>
#include <algorithm>
#include <array>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <fstream>
#include <map>
#include <numeric>
#include <random>
#include <vector>

using Vec = std::vector<float>;
using Id = uint32_t;
constexpr int D = 2048, R = 64, N = 25882, Q = 1436;
static_assert(sizeof(Id) == sizeof(float));
struct Key { Id token, label; };
struct Query { Id suite, q, i, token; };
std::array<Key, N> keys;
std::array<Query, Q> queries;
std::map<Id,std::vector<int>> bucket;

template<typename Data>
void read(const char* path, Data& info, float* dst) {
    std::ifstream src(path, std::ios::binary);
    assert(src);
    for (auto &item : info) {
        src.read(reinterpret_cast<char*>(&item), sizeof(item));
        src.read(reinterpret_cast<char*>(dst), sizeof(float)*D);
        assert(src && std::all_of(dst,dst+D,[](float x){return std::isfinite(x);}));
        dst += D;
    }
    assert(src.peek() == EOF);
}

void normalize(float* p, int n) {
    double sum = 0;
    for (int j=0;j<n;j++) sum += double(p[j])*p[j];
    assert(sum>0 && std::isfinite(sum));
    float mul = 1.0/std::sqrt(sum);
    for (int j=0;j<n;j++) p[j] *= mul;
}

void search(const char *mode, const Vec& x, int d) {
    Vec u(x);
    for(int i=0;i<N+Q;i++) normalize(&u[i*d], d);
    for(int i=0;i<Q;i++) {
        const auto &q = queries[i];
        auto p = &u[(i+N)*d];
        std::vector<std::pair<float,int>> scores;
        auto &candidates = bucket[q.token];
        for(int row:candidates) {
            auto k = &u[row*d];
            float s = cblas_sdot(d,k,1,p,1);
            scores.emplace_back(-s,row);
        }
        auto n = std::min<size_t>(scores.size(),8);
        std::partial_sort(scores.begin(),scores.begin()+n,scores.end());
        for(size_t j=0;j<n;j++){
            auto [score,row] = scores[j];
            std::printf("%s,%u,%u,%u,%u,%lu,%u,%.9g,%d\n",mode,q.suite,q.q,q.i,
                        q.token,static_cast<unsigned long>(j),keys[row].label,-score,row);
        }
    }
}

void orthogonalize(Vec& w) {
    for (int i=0;i<R;i++) {
        auto a = &w[i*D];
        for(int j=0;j<i;j++) {
            auto b = &w[j*D];
            cblas_saxpy(D,-cblas_sdot(D,a,1,b,1), b,1,a,1);
        }
        normalize(a,D);
    }
}

int main() {
#ifdef NDEBUG
#error "Compile with assertions"
#endif
    Vec x((N+Q)*D);
    read("keys.bin",keys,x.data());
    read("queries.bin",queries,x.data()+N*D);
    for(int i=0;i<N;i++) {
        assert(keys[i].token<151643 && keys[i].label<151936);
        bucket[keys[i].token].push_back(i);
    }
    std::puts("mode,suite,q,i,token,k,label,cosine,row");
    search("raw",x,D);
    Vec center(D),scale(D);
    std::vector<double> sum(D), sum2(D);
    for(int i=0;i<N;i++) {
        for(int j=0;j<D;j++) {
            double a=x[i*D+j];
            sum[j]+=a;
            sum2[j]+=a*a;
        }
    }
    for (int j=0;j<D;j++) {
        center[j]=sum[j]/N;
        scale[j]=1/std::sqrt(std::max(1e-12,(sum2[j]-sum[j]*sum[j]/N)/N));
    }
    for (int i=0;i<N+Q;i++)
        for(int j=0;j<D;j++)
            x[i*D+j]=(x[i*D+j]-center[j])*scale[j];
    search("z",x,D);

    // Randomized subspace iteration. X'XW uses only the teacher prefix.
    std::mt19937 rng(20261229);
    Vec w(R*D), y((N+Q)*R);
    for (auto &a:w) a=(rng()&1)?1.f:-1.f;
    for(int pass=0;pass<=4;pass++){
        orthogonalize(w);
        cblas_sgemm(CblasRowMajor,CblasNoTrans,CblasTrans,N+Q,R,D,1,x.data(),
                    D,w.data(),D,0,y.data(),R);
        if(pass==0) search("rp",y,R);
        if(pass==4) break;
        cblas_sgemm(CblasRowMajor,CblasTrans,CblasNoTrans,R,D,N,1,y.data(),
                    R,x.data(),D,0,w.data(),D);
    }
    search("pca",y,R);
    std::ofstream out("fit.bin",std::ios::binary);
    for(auto *v:{&center,&scale,&w,&y})
        out.write(reinterpret_cast<const char*>(v->data()),v->size()*sizeof(float));
    out.close();
    assert(out);
}
