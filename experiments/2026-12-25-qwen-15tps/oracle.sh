#!/bin/bash
# Offline, optimistic upper bound. The correct choice at every time and
# the non-overlapping matching both have access to the subsequent labels.
# None of this output is an input to the generator.
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-25-qwen-10tps/assets
t=experiments/2026-12-25-qwen-15tps
for set in 'pair prior' cross long; do
    echo "$set"
    { { tail -c 4096 "$d/search-draft.bin"; head -c 24576 "$d/gate-6144.bin"; } | od -An -v -tu4 | awk '{for(i=1;i<=NF;i++)print $i}'
      for f in $set; do grep -E '^(INPUT|TOKEN|STATS) ' "$t/fast-$f.log"; done
    } | awk '
NR<=1024 {if(NR<1024)v[$1]=1;next}
NR<=7168 {g[$1]=1;next}
$1=="INPUT"{h=NF-1;p=h;for(i=1;i<=h;i++)a[i]=$(i+1);next}
$1=="TOKEN"{
    x=$3; if($2!=p-h+1)exit 1
    if(p>h) rank[p-h]=((x in opt)?1:((x in v)?2:((x in g)?3:4)))
    a[++p]=x; for(k in opt)delete opt[k]; opt[$5]=1
    b=0
    for(j=p-1;j>=1;j--){l=0;while(l<12&&l<j&&a[j-l]==a[p-l])l++;if(l>b){b=l;w=a[j+1]}}
    if(b)opt[w]=1
    for(j=p-1;j>h&&p-j<=128;j--)if(a[j]==x)opt[a[j+1]]=1
}
$1=="STATS"{
    n=p-h-1;N+=n
    for(k=1;k<=4;k++)for(i=1;i<n;i++)if(rank[i]<=k){M[k]++;i++}
}
END{
    print "set decoded pairs singles upper_tps required_ms"
    for(k=1;k<=4;k++){m=M[k];s=N-2*m; print k,N,m,s,1000*N/(106.161*s+140.293*m),(1000*N/15-106.161*s)/m}
}'
done
