#include <metal_stdlib>
using namespace metal;

// Offsets refer to floats in the shared arena. Every dispatch has a
// single writer per destination, including all parameter reductions.
#define OP(name) kernel void name(device float *m [[buffer(0)]], constant uint *a [[buffer(1)]], uint i [[thread_position_in_grid]])
#define P(n) (m+a[n])

// X[R,D], W[K,D], Y[R,K]. Reverse passes accumulate tied weights.
OP(linear) {
    uint d=a[3], k=a[4], r=i/k, j=i%k;
    float z=0;
    for(uint l=0;l<d;l++) z+=P(0)[r*d+l]*P(1)[j*d+l];
    P(2)[i]=z;
}
OP(dx) {
    uint d=a[3], k=a[4], r=i/d, j=i%d;
    float z=0;
    for(uint l=0;l<k;l++) z+=P(0)[r*k+l]*P(1)[l*d+j];
    P(2)[i]+=z;
}
OP(dw) {
    uint d=a[3], k=a[4], j=i/d, l=i%d;
    float z=0;
    for(uint r=0;r<a[5];r++) z+=P(0)[r*k+j]*P(1)[r*d+l];
    P(2)[i]+=z;
}
OP(rms) {
    uint d=a[4], b=i*d;
    float z=0;
    for(uint j=b;j<b+d;j++) z+=P(0)[j]*P(0)[j];
    float s=rsqrt(z/d+1e-5f);
    P(3)[i]=s;
    for(uint j=0;j<d;j++) P(2)[b+j]=P(0)[b+j]*s*P(1)[j];
}
OP(rmsDX) {
    uint d=a[6], b=i*d;
    float z=0,s=P(3)[i];
    for(uint j=b;j<b+d;j++) z+=P(2)[j]*P(4)[j];
    z*=s*s/d;
    for(uint j=0;j<d;j++) P(5)[b+j]+=P(4)[b+j]*P(1)[j]*s-P(0)[b+j]*z;
}
OP(rmsDW) {
    float z=0;
    for(uint j=i;j<a[5];j+=a[4]) z+=P(0)[j]*P(1)[j]*P(2)[j/a[4]];
    P(3)[i]+=z;
}
OP(plusF) { P(2)[i]=P(0)[i]+P(1)[i%a[3]]; }
OP(reduceG) {
    float z=0;
    for(uint j=i;j<a[3];j+=a[2]) z+=P(0)[j];
    P(1)[i]+=z;
}
OP(swiglu) {
    float x=P(0)[i], s=1/(1+exp(-x));
    P(2)[i]=x*s*P(1)[i];
}
OP(swigluG) {
    float x=P(0)[i], s=1/(1+exp(-x)), g=P(2)[i];
    P(3)[i]+=g*P(1)[i]*s*(1+x*(1-s));
    P(4)[i]+=g*x*s;
}
// Packed rows restart at each sequence boundary, including for odd lengths.
// lane 0 is dense, lanes 1 and 2 select positions 0,2,... and 1,3,...
inline uint laneWidth(uint n,uint lane) { return lane ? (n+2-lane)/2 : n; }
inline uint fullRow(uint row,uint n,uint lane) {
    if(!lane) return row;
    uint width=laneWidth(n,lane);
    return row/width*n+2*(row%width)+lane-1;
}
OP(subset) {
    uint d=a[2];
    P(1)[i]+=P(0)[fullRow(i/d,a[3],a[4])*d+i%d];
}
OP(restoreRows) {
    uint d=a[2];
    P(0)[fullRow(i/d,a[3],a[4])*d+i%d]+=P(1)[i];
}
inline uint packedIndex(uint i,uint d,uint n,uint lane) {
    uint row=i/d;
    return (row/n*laneWidth(n,lane)+(row%n)/2)*d+i%d;
}
OP(replaceRows) {
    uint d=a[3], n=a[4], lane=a[5];
    if((i/d%n)%2==lane-1) P(2)[i]=P(1)[packedIndex(i,d,n,lane)];
    else P(2)[i]=P(0)[i];
}
OP(replaceGrad) {
    uint d=a[3], n=a[4], lane=a[5];
    if((i/d%n)%2==lane-1) P(1)[packedIndex(i,d,n,lane)]+=P(2)[i];
    else P(0)[i]+=P(2)[i];
}
OP(rope) {
    uint j=i*2, p=(fullRow(j/a[3],a[4],a[7])%a[4])*a[5]+j%a[5];
    float c=P(2)[p],s=P(2)[p+1],x=P(0)[j],y=P(0)[j+1];
    if(a[6]) s=-s;
    P(1)[j]+=x*c-y*s;
    P(1)[j+1]+=x*s+y*c;
}
OP(lookup) { P(2)[i]=P(1)[uint(P(0)[i/a[3]])*a[3]+i%a[3]]; }
OP(lookupG) {
    float z=0;
    for(uint j=0;j<a[4];j++)
        if(int(P(0)[j])==int(i/a[3])) z+=P(1)[j*a[3]+i%a[3]];
    P(2)[i]+=z;
}
OP(lossGrad) {
    uint v=a[5], b=i*v;
    int target=int(P(0)[i]);
    if(target<0) return;
    uint best=0;
    for(uint j=1;j<v;j++) if(P(1)[b+j]>P(1)[b+best]) best=j;
    float peak=P(1)[b+best], sum=0;
    for(uint j=b;j<b+v;j++) {
        float e=exp(P(1)[j]-peak);
        P(2)[j]=e;
        sum+=e;
    }
    for(uint j=b;j<b+v;j++) P(2)[j]/=sum;
    P(2)[b+target]-=1;
    P(3)[i]=peak-P(1)[b+target]+log(sum);
    P(4)[i]=best==uint(target)?1:0;
}

// Each query head has its own causal softmax. Two heads share K,V.
OP(scores) {
    uint d=a[3], h=a[4], n=a[5], row=fullRow(i/(d/h),n,a[6]), t=row%n;
    uint k=(row-t)*(d/2)+(i%(d/h))/2*h;
    device float *p=P(2)+i*n;
    float peak=-INFINITY,sum=0;
    for(uint j=0;j<=t;j++,k+=d/2) {
        float z=0;
        for(uint l=0;l<h;l++) z+=P(0)[i*h+l]*P(1)[k+l];
        p[j]=z*rsqrt(float(h));
        peak=max(peak,p[j]);
    }
    for(uint j=0;j<=t;j++) { p[j]=exp(p[j]-peak); sum+=p[j]; }
    for(uint j=0;j<=t;j++) p[j]/=sum;
}
OP(contextF) {
    uint d=a[3], h=a[4], n=a[5], row=fullRow(i/d,n,a[6]), t=row%n;
    uint k=(row-t)*(d/2)+(i%d)/(2*h)*h+i%h;
    float z=0;
    for(uint j=0;j<=t;j++,k+=d/2) z+=P(0)[i/h*n+j]*P(1)[k];
    P(2)[i]+=z;
}
OP(scoresG) {
    uint d=a[5], h=a[6], n=a[7], row=fullRow(i/(d/h),n,a[8]), t=row%n;
    uint k=(row-t)*(d/2)+(i%(d/h))/2*h;
    float avg=0;
    for(uint l=i*h;l<(i+1)*h;l++) avg+=P(0)[l]*P(1)[l];
    for(uint j=0;j<=t;j++,k+=d/2) {
        float z=0;
        for(uint l=0;l<h;l++) z+=P(0)[i*h+l]*P(2)[k+l];
        P(4)[i*n+j]=P(3)[i*n+j]*(z-avg)*rsqrt(float(h));
    }
}
OP(kvG) {
    uint d=a[6], h=a[7], n=a[8], row=i/(d/2), t=row%n;
    // Sum only packed queries whose original position can attend to t.
    uint lane=a[9], width=laneWidth(n,lane);
    uint start=lane ? (t+2-lane)/2 : t;
    uint q=(row/n*width+start)*d+(i%(d/2))/h*2*h+i%h;
    float k=0,v=0;
    for(uint j=start;j<width;j++,q+=d) {
        for(uint l=q;l<=q+h;l+=h) {
            k+=P(0)[l/h*n+t]*P(1)[l];
            v+=P(2)[l/h*n+t]*P(3)[l];
        }
    }
    P(4)[i]+=k;
    P(5)[i]+=v;
}

// WhiteMatter router and alternating cache snapshots.
OP(pack) { P(1)[i/a[2]*a[3]+i%a[2]]=P(0)[i]; }
OP(packG) { P(0)[i]+=P(1)[i/a[2]*a[3]+i%a[2]]; }
OP(mixF) {
    uint d=a[3],r=i/d;
    float z=0;
    for(uint j=0;j<5;j++) z+=P(0)[(r*5+j)*d+i%d]*P(1)[r*10+j];
    P(2)[i]=z;
}
OP(mixGX) {
    uint d=a[3],r=i/d/5;
    P(2)[i]+=P(0)[r*10+i/d%5]*P(1)[r*d+i%d];
}
OP(mixGW) {
    uint d=a[3];
    float z=0;
    for(uint j=0;j<d;j++) z+=P(0)[i*d+j]*P(1)[i/5*d+j];
    P(2)[i/5*10+i%5]+=z;
}
OP(parity) {
    uint src=((i/a[3])%a[4])%2;
    P(2)[i]=m[a[src]+i];
}
OP(parityG) {
    uint dst=((i/a[3])%a[4])%2;
    m[a[dst]+i]+=P(2)[i];
}
OP(shiftF) {
    P(2)[i]=(i/a[3])%a[4]==0 ? P(1)[i%a[3]] : P(0)[i-a[3]];
}
OP(shiftG) {
    if((i/a[2])%a[3]!=0) P(0)[i-a[2]]+=P(1)[i];
}

// Missing UTF-8 channels and padding use -1. lookupG already skips
// these because no nonnegative table index matches them.
OP(byteLookup) {
    int id=int(P(0)[i/a[3]]);
    P(2)[i]=id<0 ? 0.0f : P(1)[uint(id)*a[3]+i%a[3]];
}
// The lead ID is packed as ASCII 0..127 followed by C2..F4 at 128..178.
// RFC 3629 restricts the second byte for E0, ED, F0 and F4.
OP(utfMask) {
    int lead=int(P(0)[i/64])+66;
    uint j=i%64;
    if ((lead==0xe0 && j<32) || (lead==0xed && j>=32) ||
        (lead==0xf0 && j<16) || (lead==0xf4 && j>=16))
        P(1)[i]=-INFINITY;
}
