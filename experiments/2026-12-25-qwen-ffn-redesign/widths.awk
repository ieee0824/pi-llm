# Summed over the three FFN main projections and 24 layers.
# The [low,high] window, nominal cycle equivalents and useful bytes
# are distinct, overlapping observations. Do not sum them to get time.
/^STATS /{
    delete x
    for(i=2;i<=NF;i++){
        split($i,a,"=")
        s[a[1]]+=a[2]+0
        x[a[1]]=a[2]+0
    }
    if(x["flags"] || x["boost_error"] || x["v3d"]<299995000 || x["v3d"]>300005000)exit 2
    calls[0]+=x["tokens"]-1-x["verified"]-x["proposed"]
    calls[1]+=x["proposed"]
    n++
}
END {
    if(n!=2 || calls[0]!=24 || calls[1]!=53 || !s["uc_hit"]) exit 2
    for(w=0;w<2;w++){
        delete u
        for(j=3;j<=5;j++){
            for(i=0;i<=9;i++)u[i]+=s["w" w "_" j "_" i]
        }
        if (u[0]!=calls[w]*72)exit 3
        f=300000*12*calls[w]
        printf "%s\t%d\t%d\t%.5f\t%.5f\t%.5f\t%.5f\t%.5f",name,w+1,calls[w],u[1]/1000/calls[w],u[2]/1000/calls[w],u[3]/f,u[4]/f,u[5]/f
        printf "\t%.1f\t%.1f\t%.1f\t%.1f\n",u[6]/calls[w],u[7]/calls[w],u[8]/calls[w],(s["uc_hit"]+s["uc_miss"])/(calls[0]+calls[1])
    }
}
