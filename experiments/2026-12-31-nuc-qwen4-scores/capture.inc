// Include in the pinned host reference after Trace. CPU, single stream only.
#include <numeric>
static bool capture(ggml_tensor *t, bool ask, void *context) {
    auto &tr = *static_cast<Trace *>(context);
    const std::string name = ggml_get_name(t);
    const auto has = [&](const char *s){ return name.find(s)==0; };
    if (ask) return has("l_last-") || has("indexer_top_k-") || has("indexer_q-")
        || has("indexer_k_raw-") || has("indexer_pool_k_new-") || has("kqv_out-");
    check(ggml_is_contiguous(t), "noncontiguous");
    const auto n = ggml_nelements(t);
    if (has("indexer_top_k-")) {
        if (tr.pos < 2051) return true;
        auto *src = t->src[0];
        check(n==512 && src->type==GGML_TYPE_F32 && ggml_is_contiguous(src), "score shape");
        int m = ggml_nelements(src);
        const auto *s = static_cast<const float *>(src->data);
        auto *ids = static_cast<int32_t *>(t->data);
        std::vector<int32_t> rank(m), before(ids,ids+n);
        std::iota(rank.begin(),rank.end(),0);
        std::partial_sort(rank.begin(),rank.begin()+n,rank.end(),[&](int a,int b){
            return s[a]>s[b] || (s[a]==s[b] && a<b);
        });
        check(m>n && std::isfinite(s[rank[n-1]]), "missing score");
        std::sort(before.begin(),before.end());
        rank.resize(n);
        float cut=s[rank.back()];
        std::sort(rank.begin(),rank.end());
        if (before != rank) {
            tr.data << tr.pos << " swap-" << name << " " << cut << std::endl;
            if (!std::getenv("UNCHANGED")) std::copy(rank.begin(),rank.end(),ids);
        }
    }
    uint64_t h=0;
    for(int64_t i=0;i<n;i++){
        uint32_t v;
        std::memcpy(&v, static_cast<const char *>(t->data)+4*i,4);
        h=(h^v)*1099511628211ULL;
    }
    tr.data << tr.pos << " " << name << " " << h << '\n';
    if (has("l_last-39") && tr.pos%32==0) tr.data.flush();
    return true;
}
