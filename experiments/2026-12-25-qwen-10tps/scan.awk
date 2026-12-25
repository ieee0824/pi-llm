BEGIN {split("16 32 48 64 96 192",width," ")}
/^STATS / {
 delete x
 for(i=2;i<=NF;i++) { split($i,a,"="); x[a[1]]=a[2]+0 }
 if(!x["w0_0_0"]||x["flags"]||x["boost_error"])exit 1
 print "rows K weave min median max mean-TMU-us mean-idle-us mean-UC"
 for(m=0;m<2;m++)for(j=0;j<6;j++){
  key="w" m "_" j "_"
  for(i=0;i<5;i++){
   v=x[key i]; if(!v)exit 2
   k=i; while(k>0&&t[k-1]>v){t[k]=t[k-1];k--}t[k]=v
  }
  printf "%s %d %d %d %d %.2f %.2f %.1f\n",m?"768 4864":"3840 896",width[j+1],t[0],t[2],t[4],x[key "5"]/18000,x[key "6"]/18000,x[key "7"]/5
 }
}
