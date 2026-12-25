# Called only after the full trace has passed the parser in compare.go.
# Keep accepted pairs intact at the edges of a window.
BEGIN { OFS="\t" }
function fail(msg){ print FILENAME ": " msg > "/dev/stderr"; bad=1; exit 2 }
/^TOKEN / {
    if ($2 != ++tokens) fail("position")
    if (tokens>1) {
        us=$7-last
        if (us<=0) fail("time order")
        if (us<1000) {
            if (tokens<3 || prev<1000) fail("orphaned fast emission")
            hits[win]++
            pairs++
        } else {
            win=int((tokens-1)/64)
            if (!(win in first)) first[win]=tokens
            calls[win]++
        }
        end[win]=tokens
        total[win]+=us
        elapsed+=us
        prev=us
    }
    last=$7
}
/^STATS / {
    for (i=2;i<=NF;i++) {
        split($i,a,"=")
        x[a[1]]=a[2]+0
    }
    n++
}
END {
    if (bad) exit 2
    if (n!=1 || !("verified" in x) || pairs+0!=x["verified"] || tokens!=x["tokens"] ||
        elapsed!=x["decode_us"] || (tokens!=256 && x["eos"]!=1)) fail("counters")
    from=2
    for (k=0;k<=win;k++) {
        count=calls[k]+hits[k]
        if (first[k]!=from || first[k]+count-1!=end[k] || !total[k]) fail("lost output")
        printf "%s\t%d\t%d\t%d\t%d\t%d\t%.0f\t%.6f\t%.6f\n",name,first[k],end[k],count,calls[k],hits[k],total[k],count*1e6/total[k],total[k]/calls[k]/1000
        from=end[k]+1
    }
    if (from!=tokens+1) fail("incomplete")
}
