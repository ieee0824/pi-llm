"""WhiteMatter with a differentiable, direction-gated tree over the full prompt."""
import os
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1',PI_LLM_REL_LENGTH='6' if os.environ.get('PI_LLM_KIN') else '4')
from train import mx
from ten_model import Ten
from context_eval import hidden

class RecurrentWM(Ten):
    # Reserve the two coordinates of the never-input final vocabulary row
    # for a shared order and sharpness control. No extra parameters.
    def control(self):
        return self.embed.weight[23,:2]

    def matrices(self,x):
        # x: [batch, 2*(initial bindings + exchanges) + 2]. It contains
        # neither a count field, nor labels, nor a precomputed scan order.
        batch,length=x.shape
        assert length%2==0 and length>=4
        slots=length//2-1
        pairs=x[:,:-2].reshape(batch,slots,1,2)
        events=mx.broadcast_to(pairs,(batch,slots,12,2))
        sep=mx.broadcast_to(x[:,None,None,-2:-1],(batch,slots,12,1))
        basis=mx.broadcast_to(mx.arange(12)[None,None,:,None],sep.shape)
        # All possible incoming states are a basis, not known intermediate answers.
        tokens=mx.concatenate([events,sep,basis],axis=-1).reshape(-1,4)
        # Mask those two reallocated coordinates out of the output projection.
        proj=mx.concatenate([self.embed.weight[:23],mx.concatenate([
            mx.zeros((1,2)),self.embed.weight[23:,2:]],axis=1)])
        z=(self.final(hidden(self,tokens))@proj.T).reshape(batch,slots,12,24)
        return z

    def compose(self,x,z,order=None,scale=None,reset=False,queries=None):
        ctl=self.control()
        p=mx.sigmoid(4*ctl[0]) if order is None else order
        scale=mx.exp(ctl[1]) if scale is None else scale
        # Rows 0..11 are people. Colors and invalid predictions both terminate
        # the search, and can never be corrected by another record.
        states=mx.softmax(z*scale,axis=-1)
        done=mx.broadcast_to(mx.eye(24)[12:],states.shape)
        h=mx.concatenate([states,done],axis=2)
        h=self.fold(h,p,reset)
        if queries is None:
            return h[mx.arange(x.shape[0]),0,x[:,-1]]
        return h[mx.arange(x.shape[0])[:,None],0,queries]

    @staticmethod
    def fold(h,p,reset=False):
        while h.shape[1]>1:
            half=h.shape[1]//2
            a,b=h[:,:2*half:2],h[:,1:2*half:2]
            if reset:
                merged=p*b+(1-p)*a
            else:
                merged=p*(b@a)+(1-p)*(a@b)
            h=mx.concatenate([merged,h[:,-1:]],axis=1) if h.shape[1]%2 else merged
        return h

    def __call__(self,x,queries=None):
        return self.compose(x,self.matrices(x),queries=queries)
