"""Expand the 384-wide checkpoint into a dense 1152-wide WhiteMatter model."""
import mlx.core as mx
from train import D,F,L,H
def widen(weights):
    d=weights['embed.weight'].shape[1]
    f=weights['layers.0.up.weight'].shape[0]
    copies=D//d
    assert D==copies*d and d%(2*H)==0 and F>=f
    # Repeat full heads together. Each duplicated input contributes a share
    # of its previous coefficient. The unequal shares break gradient symmetry.
    def split(w,n):
        k=w.shape[-1]
        ids=mx.arange(n)%k
        factors=1+.12*mx.random.uniform(low=-1.,high=1.,shape=(n,))
        sums=mx.zeros((k,)).at[ids].add(factors)
        return w[...,ids]*(factors/sums[ids])
    result={}
    for name,w in weights.items():
        if name=='boundary':
            z=mx.tile(w,(1,1,1,copies,1,1))
        elif name.startswith('kn.') or name.endswith('router.bias'):
            z=w
        elif name.endswith('router.weight'):
            z=split(w.reshape(-1,3,d),D).reshape(-1,3*D)
        elif name=='embed.weight':
            z=mx.tile(w,(1,copies))
        elif name=='final.weight':
            # Tied logits contain three dot products after expansion.
            z=mx.tile(w,(copies,))/copies
        elif w.ndim==1:
            z=mx.tile(w,(copies,))
        elif name.endswith('down.weight'):
            z=mx.tile(split(w,F),(copies,1))
        elif name.endswith(('up.weight','gate.weight')):
            z=split(w,D)[mx.arange(F)%f]
        else:
            assert w.shape[1]==d and w.shape[0] in (d,d//2),name
            z=mx.tile(split(w,D),(copies,1))
        result[name]=z
    return result
