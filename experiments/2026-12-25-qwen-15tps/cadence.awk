# TOKEN timestamps are cumulative Pi microseconds. Group an immediately
# released second prediction with the call which verified it. Refuse to
# classify a run unless the firmware's hit count and duration agree.
function bad(reason){print FILENAME ": " reason > "/dev/stderr";fail=1;exit 2}
/^TOKEN /{
    if($2!=++i)bad("position")
    if(i>1){
        dt=$7-last
        if(dt<=0)bad("clock")
        if(dt<1000){
            if(!pending)bad("orphan second")
            pairs++;hits++;pus+=pending+dt
            if(pending+dt<2000000/15)fast++
            pending=0
        }else{
            if(pending){others++;ous+=pending}
            pending=dt
        }
        sum+=dt
    }
    last=$7
}
/^STATS /{
    delete x
    for(j=2;j<=NF;j++){split($j,z,"=");x[z[1]]=z[2]+0}
    if(x["flags"]||x["boost_error"]||!("verified" in x))bad("status")
    if(hits!=x["verified"]||sum!=x["decode_us"]||i!=x["tokens"])bad("accounting")
    if(pending){others++;ous+=pending}
    queries++;tokens+=i-1
    rejected+=x["proposed"]-hits
    if (detail) {
        different=others-prior
        if (!hits||!different||!sum)bad("incomplete per-question breakdown")
        left=1000000*(i-1)/15
        # These are budget calculations at today's mix, not predictions.
        # Hold the other calls at their observed total duration.
        printf "input=%d n=%d pair=%d/%d pair_ms=%.3f other=%d other_ms=%.3f tok_s=%.5f to15_pair_ms=%.3f to15_other_ms=%.3f\n",
          queries,i-1,hits,x["proposed"],(pus-pp)/hits/1000,different,
          (ous-op)/different/1000,(i-1)*1e6/sum,
          (left-(ous-op))/hits/1000,(left-(pus-pp))/different/1000
        prior=others;pp=pus;op=ous
    }
    pending=sum=i=hits=0
}
END{
    if(fail||i||!pairs||!others||tokens!=others+2*pairs)exit 1
    printf "q=%d n=%d pairs=%d mean_ms=%.3f pair_tok_s=%.4f under_133ms=%d other=%d (incl_reject=%d) other_ms=%.3f all_tok_s=%.4f\n",queries,tokens,pairs,pus/(1000*pairs),pairs*2e6/pus,fast,others,rejected,ous/(1000*others),tokens*1e6/(pus+ous)
}
