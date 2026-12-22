// Opt-in test kernels. Scalar products always visit the reduction dimension
// in ascending order. Overflow threads do nothing, even for partial groups.
#define TILE(name) kernel void name(device float *m [[buffer(0)]], constant uint *a [[buffer(1)]], uint i [[thread_position_in_grid]], uint count [[threads_per_grid]])
inline float4 readFour(device const float *v) {
    return float4(v[0],v[1],v[2],v[3]);
}
inline void putFour(device float *v,float4 z) {
    v[0]=z.x; v[1]=z.y; v[2]=z.z; v[3]=z.w;
}
inline void accumulateFour(device float *v,float4 z) {
    v[0]+=z.x; v[1]+=z.y; v[2]+=z.z; v[3]+=z.w;
}

// X[R,D] W[K,D]^T. Four rows share each group of W values.
TILE(linear) {
    uint d=a[3], k=a[4], n=count/k;
    if (((n|d|k)&3) || k<16 || d<16) {
        uint r=i/k, j=i%k;
        float z=0;
        for(uint l=0;l<d;l++) z+=P(0)[r*d+l]*P(1)[j*d+l];
        P(2)[i]=z;
        return;
    }
    if(i>=count/16)return;
    uint r=i/(k/4)*4, j=i%(k/4)*4;
    float4 z0=0,z1=0,z2=0,z3=0;
    for(uint l=0;l<d;l++){
        device const float *w=P(1)+j*d+l;
        device const float *x=P(0)+r*d+l;
        float4 u=float4(w[0],w[d],w[2*d],w[3*d]);
        z0+=x[0]*u; z1+=x[d]*u; z2+=x[2*d]*u; z3+=x[3*d]*u;
    }
    device float *dst=P(2)+r*k+j;
    putFour(dst,z0);putFour(dst+k,z1);
    putFour(dst+2*k,z2);putFour(dst+3*k,z3);
}

// G[R,K] W[K,D]
TILE(dx) {
    uint d=a[3], k=a[4], n=count/d;
    if (((n|d)&3) || k<16 || d<16) {
        uint r=i/d, j=i%d;
        float z=0;
        for(uint l=0;l<k;l++) z+=P(0)[r*k+l]*P(1)[l*d+j];
        P(2)[i]+=z;
        return;
    }
    if(i>=count/16)return;
    uint r=i/(d/4)*4,j=i%(d/4)*4;
    float4 z0=0,z1=0,z2=0,z3=0;
    for(uint l=0;l<k;l++){
        float4 w=readFour(P(1)+l*d+j);
        device const float *g=P(0)+r*k+l;
        z0+=g[0]*w; z1+=g[k]*w; z2+=g[2*k]*w; z3+=g[3*k]*w;
    }
    device float *dst=P(2)+r*d+j;
    accumulateFour(dst,z0);accumulateFour(dst+d,z1);
    accumulateFour(dst+2*d,z2);accumulateFour(dst+3*d,z3);
}

// G[R,K]^T X[R,D]
TILE(dw) {
    uint d=a[3], k=a[4], n=a[5];
    if (((k|d)&3) || k<16 || d<16) {
        uint j=i/d, l=i%d;
        float z=0;
        for(uint r=0;r<n;r++) z+=P(0)[r*k+j]*P(1)[r*d+l];
        P(2)[i]+=z;
        return;
    }
    if(i>=count/16)return;
    uint j=i/(d/4)*4,l=i%(d/4)*4;
    float4 z0=0,z1=0,z2=0,z3=0;
    for(uint r=0;r<n;r++){
        float4 g=readFour(P(0)+r*k+j);
        float4 x=readFour(P(1)+r*d+l);
        z0+=g.x*x; z1+=g.y*x; z2+=g.z*x; z3+=g.w*x;
    }
    device float *dst=P(2)+j*d+l;
    accumulateFour(dst,z0);accumulateFour(dst+d,z1);
    accumulateFour(dst+2*d,z2);accumulateFour(dst+3*d,z3);
}
#undef TILE
