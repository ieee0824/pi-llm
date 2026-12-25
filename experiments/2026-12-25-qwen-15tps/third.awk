# Report all actual proposals, including failures and the final head
# calculation for a fully accepted triple. No extension or teacher forcing.
/^STATS /{
    delete x
    for(i=2;i<=NF;i++){split($i,a,"=");x[a[1]]=a[2]+0}
    if(!("depth3_n1" in x)||x["flags"]||x["boost_error"]){bad=1;exit 2}
    t=0; out=0
    for(i=1;i<=3;i++){
        k=x["depth3_n" i]; us=x["depth3_us" i]
        count[i]+=k; times[i]+=us
        out+=i*k
        t+=us
    }
    if(t>x["decode_us"] || out>x["tokens"]-1){bad=1;exit 3}
    queries++; total+=x["tokens"]-1;elapsed+=x["decode_us"]
    issued+=x["proposed"];hit+=x["verified"]
}
END{
    if(bad||!queries||!elapsed)exit 1
    calls=0; tokens=0; dt=0
    for(i=1;i<=3;i++){
        calls+=count[i]
        tokens+=i*count[i]
        dt+=times[i]
        if(count[i])printf "kept=%d n=%d mean_ms=%.4f rate=%.5f\n",i,count[i],times[i]/1000/count[i],i*count[i]*1e6/times[i]
    }
    if(calls)printf "triple_calls=%d kept=%d yield=%.4f mean_ms=%.4f rate=%.5f\n",calls,tokens,tokens/calls,dt/1000/calls,tokens*1e6/dt
    printf "queries=%d all=%d verified=%d/%d all_tok_s=%.5f\n",queries,total,hit,issued,total*1e6/elapsed
}
