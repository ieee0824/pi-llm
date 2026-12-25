# Measured counters only. GPU window and cycle totals are not additive.
# Use one file per run. Decode QPU calls with n=1 and n=2 are separated.
# Buckets are keyed by dimensions. qkv+o includes both 1152 and 768
# rows. o+misc includes the 128-row O tail as well as other shapes.
BEGIN {split("q1 qkv+o out gate up down o+misc down-end gate-end up-end both-end twin",label," ")}
/^STATS /{
    delete x
    for(i=2;i<=NF;i++) {
        split($i,z,"=")
        x[z[1]]=z[2]+0
        if (z[1]~/^w[01]_/) stats[z[1]]+=z[2]
    }
    if(x["flags"]||x["boost_error"]||!x["v3d"]||x["tokens"]<=1)exit 2
    if(x["v3d"]<299995000 || x["v3d"]>300005000) exit 3
    # Nominal 300 MHz. Measurement jitter is below 0.002%.
    freq=300000000
    calls+=x["tokens"]-1-x["verified"]
    two+=x["proposed"]
    total+=x["tokens"]-1
}
END {
    if (!total || !freq) exit 1
    printf "%s generated=%d calls=%d one=%d two=%d\n",FILENAME,total,calls,calls-two,two
    for(w=0;w<2;w++) {
        nb=w?two:calls-two
        if (!nb) continue
        f=freq*12*nb/1000
        printf "n=%d per call, in ms or thousands of events\n", w+1
        printf "%-9s%7s%8s%8s%8s%8s%8s%8s%8s%8s%9s\n","name","jobs","low","high","exec","TMU","idle","IC(k)","UC(k)","L2(k)","VDW"
        for(s=0;s<12;s++) {
            p="w" w "_" s "_"
            for(i=0;i<10;i++) v[i]=stats[p i]
            if (!v[0])continue
            printf "%-9s%7.2f%8.3f%8.3f%8.3f%8.3f%8.3f%8.1f%8.1f%8.1f%9.3f\n",label[s+1],v[0]/nb,v[1]/1e3/nb,v[2]/1e3/nb,v[3]/f,v[4]/f,v[5]/f,v[6]/1e3/nb,v[7]/1e3/nb,v[8]/1e3/nb,v[9]/f
        }
        if (stats["w" w "_5_0"] != 24*nb) exit 4
    }
}
