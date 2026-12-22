
// Added to scoresG in the experiment only. For one selected head of
// each output parity, a[9] points to the (read-only) labels arena.
// The boundary key occupies position zero. Input token p uses key p+1.
    if (a[9] && i%(d/h)==0) {
        int code=int(P(9)[row])/AP_STRIDE;
        if (code>1) {
            uint desired=uint(code-1);
            for (uint j=0;j<=t;j++) {
                float grad=P(3)[i*n+j]-(j==desired ? 1.0f : 0.0f);
                P(4)[i*n+j]+=AP_SCALE*grad*rsqrt(float(h));
            }
        }
    }
