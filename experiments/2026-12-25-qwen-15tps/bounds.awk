# Read the intervals seen at the USB interface from one-or-two-position
# greedy logs. Only the number, not the identities, of the rejected calls
# is generally known. Bound their total duration separately on each prompt.
function bad(s) {print FILENAME ": " s > "/dev/stderr"; failed=1;exit 2}
function push(t,  j) {
    for(j=++used;j>1 && t<values[j-1];--j) values[j]=values[j-1]
    values[j]=t
}
/^TOKEN /{
    if ($2!=++nr) bad("position")
    if (nr>1) {
        dt=$7-last
        if (dt<=0) bad("clock")
        if (dt<1000) {
            if (!pending) bad("orphan")
            hits++; accepted+=pending+dt;pending=0
        } else {
            if (pending) push(pending)
            pending=dt
        }
    }
    last=$7
}
/^STATS /{
    delete x
    for(i=2;i<=NF;i++) {split($i,z,"=");x[z[1]]=z[2]+0}
    if(x["flags"]||x["boost_error"]||hits!=x["verified"]||nr!=x["tokens"])bad("status")
    if(pending)push(pending)
    rejected=x["proposed"]-hits
    if(rejected<0||rejected>used||nr-1!=hits*2+used)bad("counts")
    lo=hi=us=0
    for(i=1;i<=used;i++) {
        us+=values[i]
        if(i<=rejected)lo+=values[i]
        if(i>used-rejected)hi+=values[i]
    }
    if (us+accepted!=x["decode_us"]) bad("elapsed")
    if ("miss_us" in x) {
        if(x["miss_us"]<lo||x["miss_us"]>hi||x["pair_us"]!=accepted||x["one_us"]+x["miss_us"]!=us)bad("timer breakdown")
        timed++; missus+=x["miss_us"]; singles+=x["one_us"]
    }
    q++;calls+=used+hits;tokens+=nr-1;tokpairs+=hits
    rejectedN+=rejected;soloN+=used-rejected;minmiss+=lo;maxmiss+=hi
    pairus+=accepted;total+=us+accepted
    pending=nr=used=hits=accepted=0
}
END {
    if(failed||nr||!soloN||!tokpairs||!rejectedN||timed && timed!=q)exit 1
    a=tokens*1e6
    o=soloN+rejectedN
    printf "q=%d n=%d s=%d r=%d p=%d tok/s=%.4f mean_pair_ms=%.3f all_paired=%.4f reject_free_best=%.4f miss_to_single_range=%.4f..%.4f\n",q,tokens,soloN,rejectedN,tokpairs,a/total,pairus/1000/tokpairs,2e6*tokpairs/pairus,a/(total-maxmiss),a/(pairus+(total-pairus-minmiss)*o/soloN),a/(pairus+(total-pairus-maxmiss)*o/soloN)
    if(timed)printf " measured one=%.3f miss=%.3f pair=%.3f ms; modeled oracle_reject=%.4f tok/s; need_save=%.3f ms/token\n",singles/soloN/1000,missus/rejectedN/1000,pairus/tokpairs/1000,a/(pairus+singles*o/soloN),(total-a/15)/tokens/1000
}
