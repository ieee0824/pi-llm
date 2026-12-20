from context_eval import mx,hidden,logits

def score(m,rs,trace=True,batch_size=256):
    # Use exact causal recurrence at inference, not parallel training estimates.
    x=mx.array(rs)
    pred=[];steps=[]
    for i in range(0,len(x),batch_size):
        ctx=x[i:i+batch_size,:-1]
        # Never supply the two intermediate labels during inference.
        for j in range(3 if trace else 1):
            guess=mx.argmax(logits(m,hidden(m,ctx)),axis=-1)
            ctx=mx.concatenate([ctx,guess[:,None].astype(mx.int32)],axis=1)
        if trace:steps.extend(ctx[:,-3:-1].tolist())
        pred.extend(guess.tolist())
    hits=[p==r[-1] for p,r in zip(pred,rs,strict=True)]
    return dict(n=len(rs),hits=sum(hits),acc=sum(hits)/len(rs),
        keep=sum(ok for ok,r in zip(hits,rs) if r[8]==21)*2/len(rs),
        swap=sum(ok for ok,r in zip(hits,rs) if r[8]==20)*2/len(rs),
        all16=sum(all(hits[i:i+16]) for i in range(0,len(hits),16))*16/len(hits),
        predictions=pred,generated_steps=steps)
