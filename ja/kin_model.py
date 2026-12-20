"""Two applications of the same recurrent operator: facts and query paths."""
import os
os.environ['PI_LLM_KIN']='1'
from recurrent_wm import RecurrentWM,mx,hidden
from kin_data import rels

class KinWM(RecurrentWM):
    def encode(self,facts):
        # All three request types and all candidate entities in one pass.
        b,s,_=facts.shape
        shape=(b,s,3,12)
        f=mx.broadcast_to(facts[:,:,None,None,:],shape+(3,))
        u=mx.broadcast_to(mx.array(rels)[None,None,:,None,None],shape+(1,))
        q=mx.broadcast_to(mx.arange(12)[None,None,None,:,None],shape+(1,))
        inp=mx.concatenate([f,u,mx.full(shape+(1,),18),q],axis=-1).reshape(-1,6)
        y=self.final(hidden(self,inp))
        return (y@self.embed.weight[:12].T).reshape(b,s,3,12,12)

    def read(self,z,question,control=None,order=None,reverse_path=False):
        b,s=z.shape[:2]
        c=self.control() if control is None else control
        p=mx.sigmoid(4*c[0]) if order is None else order
        states=mx.softmax(mx.exp(c[1])*z,axis=-1).transpose(0,2,1,3,4).reshape(b*3,s,12,12)
        # An unchanged state keeps looking. A non-self transition is terminal
        # for this hop; no self facts are allowed in the data.
        keep=states*mx.eye(12)
        top=mx.concatenate([keep,states-keep],axis=-1)
        h=mx.concatenate([top,mx.broadcast_to(mx.eye(24)[12:],top.shape)],axis=-2)
        combined=self.fold(h,p)[:,0,:12]
        table=(combined[:,:,:12]+combined[:,:,12:]).reshape(b,3,12,12)
        # Query is in prefix notation, e.g. location(parent(owner(key))).
        path=table[mx.arange(b)[:,None],question[:,:-1]-12]
        full=self.fold(path,1-p if reverse_path else p)
        return full[mx.arange(b),0,question[:,-1]]

    def __call__(self,facts,question):
        return self.read(self.encode(facts),question)
