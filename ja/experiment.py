"""Scaled-down WhiteMatter experiment. Parallel passes for training, exact validation."""
from train import B,D,F,H,L,T,V,Model,nn,mx,train,rotate,dataset
import sys

class Mixer(nn.Module):
    def __init__(self,k):
        super().__init__()
        self.pre = nn.RMSNorm(D,eps=1e-5)
        self.router = nn.Linear(D*3,L*k)
        self.router.weight *= .02
        self.router.bias = mx.eye(L)[:k].reshape(-1)
        self.post = nn.RMSNorm(D,eps=1e-5)
        self.proj = [nn.Linear(D,D//2,bias=False) for _ in range(k)]
    def __call__(self,states):
        h = self.pre(states)
        a = self.router(h[:,:,::2].reshape(B,T,-1)).reshape(B,T,-1,L)
        z = self.post(a@h)
        return [p(z[:,:,i]).reshape(B,T,-1,H).transpose(0,2,1,3) for i,p in enumerate(self.proj)]

class WM(Model):
    def __init__(self,k):
        super().__init__()
        self.k = k
        for b in self.layers:
            del b['k'],b['v']
        self.kmix, self.vmix = Mixer(k), Mixer(k)
        self.kn = [nn.RMSNorm(H,eps=1e-5) for _ in range(k)]
        self.boundary = mx.random.normal((2,k,1,D//(2*H),1,H))*.1
    def pool(self,h):
        ks = [rotate(n(x)) for n,x in zip(self.kn,self.kmix(h))]
        return mx.stack([mx.stack(ks),mx.stack(self.vmix(h))])
    def step(self,x,cache):
        states=[]
        for l,b in enumerate(self.layers):
            states.append(x)
            j=l%self.k
            k,v = [mx.concatenate([mx.broadcast_to(self.boundary[r,j],(B,D//(2*H),1,H)),
                                   cache[r,j,:,:,:-1]],axis=2) for r in range(2)]
            q = rotate(b.q(b.att(x)).reshape(B,T,-1,H).transpose(0,2,1,3))
            z = mx.fast.scaled_dot_product_attention(q,k,v,scale=H**-0.5,mask='causal')
            x = x+b.out(z.transpose(0,2,1,3).reshape(B,T,D))
            y=b.ff(x)
            x=x+b.down(nn.silu(b.gate(y))*b.up(y))
        return x,mx.stack(states,axis=2)
    def __call__(self,tokens,passes=2,groups=None):
        if groups is None: groups=self.groups
        x=self.embed(tokens[:,:-1])
        cache=self.pool(mx.broadcast_to(x[:,:,None],(B,T,L,D)))
        for i in range(passes):
            for g in range(groups):
                y,h=self.step(x,cache)
                if groups>1:
                    mask=(mx.arange(T)%groups==g)[:,None]
                    if i==0 and g==0: combined=y
                    combined=mx.where(mask,y,combined)
                if i==passes-1 and g==groups-1: break
                new=self.pool(h)
                cache=new if groups==1 else mx.where(mask,new,cache)
                if passes>2: mx.eval(cache)
        logits=self.embed.as_linear(self.final(y if groups==1 else combined))
        target=tokens[:,1:]
        return (nn.losses.cross_entropy(logits,target)*(target!=0)).sum()/(target!=0).sum()

if __name__ == "__main__":
    for variant in (list(map(int,sys.argv[1:])) or [0,2,5,-2]):
        k=abs(variant)
        mx.random.seed(42)
        m=WM(k) if k else Model()
        if k: m.groups=2 if variant<0 else 1
        print('channels',k or 'baseline','groups',m.groups if k else 1)
        train(m,350,False)
        if k:
            for n,g in [(1,1),(2,1),(2,2),(2,4),(T,1)]:
                print('first 16',n,g,m(dataset[:B],n,g).item())
        else: print('first 16',m(dataset[:B]).item())
