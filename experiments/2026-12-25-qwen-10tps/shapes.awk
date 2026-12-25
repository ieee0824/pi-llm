# Time per continuation token. min/max bracket the VC4 completion observed
# by the ARM. Idle includes the time between completion and counter stop.
BEGIN{split("q1 q2 out gate up down head dend gend uend",labels," ")}
/^STATS /{
 delete x
 for(i=2;i<=NF;i++){split($i,t,"=");x[t[1]]=t[2]+0}
 n=x["tokens"]-1
 if(n<=0||!x["v3d"])next
 if(x["flags"]||x["boost_error"])exit 2
 hz=x["v3d"]*12/1000
 printf "%s n=%d wall=%.3f\n%-5s%7s%8s%8s%8s%8s%8s%8s%8s%9s%9s\n",FILENAME,n,x["decode_us"]/1e3/n,"shape","jobs","min","max","window","exec","TMU","idle","other","UC(k)","L2(k)"
 sum=0
 for(i=1;i<=10;i++){
  if (i>=8 && !("j" labels[i] "_n" in x)) continue
  p="j" labels[i] "_"
  jobs=x[p"n"];lo=x[p"min"]/1e3;hi=x[p"max"]/1e3
  a=x[p"exec"]/hz;b=x[p"tm"]/hz;c=x[p"idle"]/hz
  sum+=jobs
  printf "%-5s%7.1f%8.3f%8.3f%8.3f%8.3f%8.3f%8.3f%8.3f%9.1f%9.1f\n",labels[i],jobs/n,lo/n,hi/n,(hi-lo)/n,a/n,b/n,c/n,(hi-a-b-c)/n,x[p"uc"]/1e3/n,x[p"l2"]/1e3/n
 }
 if(sum!=x["jobs"])exit 1
}
