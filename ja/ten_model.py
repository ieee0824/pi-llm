"""WhiteMatter 10M. Evaluate only positions in the active cyclic group."""
import os
os.environ["PI_LLM_TEN"]="1"
from train import B,H,L,D,T,V,mx,nn
from experiment import WM

def rotate_group(x,positions):
    freq=mx.array([10000**(-2*i/H) for i in range(H//2)])
    angle=positions[:,None]*freq
    c,s=mx.cos(angle),mx.sin(angle)
    a,b=x[...,::2],x[...,1::2]
    return mx.stack([a*c-b*s,b*c+a*s],axis=-1).reshape(x.shape)

class Ten(WM):
    def __init__(self):
        super().__init__(2)

    def group_pool(self,h,pos):
        # Mixers share the same parameters for both interleaved groups.
        branches=[]
        for r,m in enumerate([self.kmix,self.vmix]):
            z=m.pre(h)
            a=m.router(z[:,:,::2].reshape(B,len(pos),-1)).reshape(B,len(pos),2,L)
            z=m.post(a@z)
            proj=[]
            for i,p in enumerate(m.proj):
                kv=p(z[:,:,i]).reshape(B,len(pos),-1,H).transpose(0,2,1,3)
                if r==0:
                    kv=rotate_group(self.kn[i](kv),pos)
                proj.append(kv)
            branches.append(mx.stack(proj))
        return mx.stack(branches)

    def cyclic(self,batch,answer_only=False,warmup=0,inputs=None):
        n=batch.shape[1]-1
        x=self.embed(batch[:,:-1]) if inputs is None else inputs
        pos=mx.arange(n)
        full=self.group_pool(mx.broadcast_to(x[:,:,None],(B,n,L,D)),pos)
        cache=[full[:,:,:,:,g::2] for g in range(2)]
        output=[]
        # Optional extra forward sweeps. Keep the last two sweeps for gradients.
        turns=4+2*warmup
        for turn in range(turns):
            g=turn%2
            positions=pos[g::2]
            h=x[:,g::2]
            states=[]
            # kv slot zero is the learned boundary; query i sees slots 0..i.
            mask=mx.arange(n)[None,:]<=positions[:,None]
            past=mx.stack(cache,axis=-2).reshape(2,2,B,D//(2*H),n,H)
            past=mx.concatenate([mx.broadcast_to(self.boundary,(2,2,B,D//(2*H),1,H)),past[...,:-1,:]],axis=-2)
            for l,b in enumerate(self.layers):
                states.append(h)
                q=b.q(b.att(h)).reshape(B,n//2,-1,H).transpose(0,2,1,3)
                q=rotate_group(q,positions)
                z=mx.fast.scaled_dot_product_attention(q,past[0,l%2],past[1,l%2],scale=H**-.5,mask=mask)
                h=h+b.out(z.transpose(0,2,1,3).reshape(B,n//2,D))
                y=b.ff(h)
                h=h+b.down(nn.silu(b.gate(y))*b.up(y))
            if turn<turns-1:
                cache[g]=self.group_pool(mx.stack(states,axis=2),positions)
                if turn<turns-4:
                    cache[g]=mx.stop_gradient(cache[g])
            if turn>=turns-2:
                output.append(h)
        h=mx.stack(output,axis=2).reshape(B,n,D)
        if answer_only=='trace':
            return self.embed.as_linear(self.final(h[:,-3:]))
        if answer_only:
            return self.embed.as_linear(self.final(h[:,-1]))
        logits=self.embed.as_linear(self.final(h))
        targets=batch[:,1:]
        return (nn.losses.cross_entropy(logits,targets)*(targets!=0)).sum()/(targets!=0).sum()
