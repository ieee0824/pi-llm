typedef unsigned U;
typedef U fn(const U *, U *, U);
extern fn base, four, move, paired;
enum { N=4864, M=4608 };
static U a[N+64], b[N+64], in[N+64], saved[N+64], init[N+64];
static U status(void){ U r; __asm__ volatile("vmrs %0,fpscr":"=r"(r)::"memory"); return r; }
static void quit(U rc){
    U block[2]={0x20026,rc};
    register U r0 __asm__("r0")=0x20;
    register U *r1 __asm__("r1")=block;
    __asm__ volatile("svc 0x123456"::"r"(r0),"r"(r1):"memory");
    __builtin_unreachable();
}
#define CHECK(c) do { if (!(c)) quit(__LINE__); } while (0)
static void test(U n, U tile, U expect){
    fn *f[3]={four,move,paired};
    for(U i=0;i<n+64;i++) {a[i]=init[i]; saved[i]=in[i];}
    U before=status();
    for(U i=0;i<n;i+=tile){
        CHECK(base(in+32+i,a+32+i,tile)==expect && before==status());
    }
    for(U j=0;j<3;j++){
        for(U i=0;i<n+64;i++) b[i]=init[i];
        for(U i=0;i<n;i+=tile){
            CHECK(f[j](in+32+i,b+32+i,tile)==expect && before==status());
        }
        for(U i=0;i<n+64;i++) CHECK(a[i]==b[i] && in[i]==saved[i]);
    }
}
void generate(void){
    const U *data=(const U *)0x08000000;
    for(U layer=0;layer<24;layer++) for(U pos=0;pos<2;pos++){
        for(U i=0;i<M;i++){
            init[32+i]=data[layer*13312+3584+N*pos+i];
            in[32+i]=data[((layer+7)%24)*13312+3584+M*pos+i];
        }
        test(M,M,0); test(M,256,0);
    }
    U state=0x4631;
    U vals[]={0,0x80000000,1,0x80000001,0x7f7fffff,0xff7fffff,0x3f800000,0xbf800000};
    for(U i=0;i<N+64;i++){
        state=1664525*state+1013904223;
        in[i]=(i%16<8)?vals[i%8]:state&0xff7fffff;
        init[i]=(i%16<8)?vals[(i+3)%8]:(~state)&0xff7fffff;
    }
    for(U n=8;n<=N;n+=8)test(n,n,0);
    U bad[]={0x7f800000,0xff800000,0x7fc00001,0xff800001};
    for(U i=0;i<256;i++)for(U j=0;j<4;j++){
        U old=in[32+i]; in[32+i]=bad[j];
        test(256,256,256-(i&~7u));
        in[32+i]=old;
    }
    quit(250);
}
