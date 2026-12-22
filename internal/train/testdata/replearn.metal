    // Test-only encoding: -1 ignores a row, -2-token penalizes that
    // token. Softmax over all the *other* logits avoids dividing by
    // 1-p in float32 when the model is virtually certain.
    if(target < -1) {
        uint neg=uint(-2-target);
        float alt=P(1)[b+(neg==0?1:0)];
        for(uint j=0;j<v;j++) if(j!=neg) alt=max(alt,P(1)[b+j]);
        float sum=0;
        for(uint j=0;j<v;j++) {
            float e=(j==neg?0.0f:exp(P(1)[b+j]-alt));
            sum+=e;
            P(2)[b+j]=e;
        }
        float delta=P(1)[b+neg]-alt-log(sum);
        float e=exp(-abs(delta));
        float p=(delta>=0 ? 1.0f : e)/(1.0f+e);
        float w=UL_WEIGHT*p;
        for(uint j=0;j<v;j++) P(2)[b+j]*=-w/sum;
        P(2)[b+neg]=w;
        float logTerm=(e<0.001f) ? e*(1.0f-0.5f*e) : log(1.0f+e);
        P(3)[i]=UL_WEIGHT*(max(delta,0.0f)+logTerm);
        return;
    }
