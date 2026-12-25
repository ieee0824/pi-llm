# Prevalidate each log with 10tps/compare.go, including both top scores.
# One sample here contains one or more whole answers, never startup.
BEGIN { OFS="\t"; minrate=1e30 }
function bad(msg) {print FILENAME ": " msg > "/dev/stderr"; failed=1; exit 2}
function data(v,i,item) {
    delete v
    for(i=2;i<=NF;i++){
        split($i,item,"=")
        if(item[1]=="text")break
        v[item[1]]=item[2]+0
    }
}
/^PREFIX / {bad("unexpected prefix cache")}
/^STATS / {
    data(x)
    if (x["flags"] || x["boost_error"] || x["temp_mc"]<=0 || x["temp_mc"]>=79000) bad("flags or temperature")
    if (x["run_arm"]<999995000 || x["run_arm"]>1000005000 || x["end_arm"]<999995000 || x["end_arm"]>1000005000 ||
        x["idle_arm"]<699995000 || x["idle_arm"]>700005000 ||
        x["v3d"]<299995000 || x["v3d"]>300005000) bad("clock")
    if (x["tokens"]<2 || !x["decode_us"] || !x["d_ff"] || !x["d_down"]) bad("timings")
    for (k in x) s[k]+=x[k]
    n++
    if(x["temp_mc"]>temp)temp=x["temp_mc"]
    t=(x["tokens"]-1)*1e6/x["decode_us"]
    if(t<minrate)minrate=t
    if(t>maxrate)maxrate=t
    if(prompts) {
        printf "%s\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\n",name,n,x["tokens"],x["proposed"],x["verified"],x["first_us"]/1e6,t,x["d_ff"]/(x["tokens"]-1)/1e3,x["d_down"]/(x["tokens"]-1)/1e3 >> prompts
    }
}
/^RESULT / {
    data(y)
    receive+=y["wall_us"]-y["wall_first_us"]
    r++
}
END {
    if(failed)exit 2
    if (r!=n || n!=want || !receive)bad("incorrect answer count")
    count=s["tokens"]-n
    us=s["decode_us"]
    left=us-s["d_ff"]-s["d_down"]
    if (left<=0)bad("remaining time")
    printf "%s\t%s\t%d\t%d\t%d\t%d\t%d\t%.0f",name,crc,n,s["tokens"],count,s["proposed"],s["verified"],us
    printf "\t%.6f\t%.6f\t%.6f\t%.6f",count*1e6/us,count*1e6/receive,minrate,maxrate
    printf "\t%.6f\t%.6f\t%.6f\t%.6f",us/(1000*count),s["d_ff"]/(1000*count),s["d_down"]/(1000*count),left/(1000*count)
    printf "\t%.6f\t%.6f\t%.6f\t%.3f\n",s["first_us"]/(1e6*n),s["total_us"]/1e6,s["tokens"]*1e6/s["total_us"],temp/1000
}
