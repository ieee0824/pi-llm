# Reduce STATS fields from completed Pi decode spans (prefill excluded).
/^STATS / {
  delete x
  for(i=2;i<=NF;i++){split($i,p,"=");x[p[1]]=p[2]+0}
  n=x["tokens"]-1; if (n<=0 || !x["br_n"]) next
  if(x["flags"]!=0 || x["boost_error"]!=0 || x["br_n"]+x["dep_n"]+x["cache_n"]!=n) exit 2
  hz=x["v3d"]*12/1000
  printf "%s n=%d jobs=%.1f polls=%.0f/step %0.1f/job\n",FILENAME,n,x["jobs"]/n,x["polls"]/n,x["polls"]/x["jobs"]
  printf "  ms total=%.3f gpu=%.3f submit=%.3f during=%.3f wait=%.3f invalidate=%.3f collect=%.3f head=%.3f\n",x["decode_us"]/1e3/n,x["gpu_us"]/1e3/n,x["submit"]/1e3/n,x["during"]/1e3/n,x["wait"]/1e3/n,x["invalidate"]/1e3/n,x["collect"]/1e3/n,x["d_head"]/1e3/n
  printf "  ms/12QPU active=%.3f tmu_stall=%.3f idle=%.3f scoreboard=%.3f vdw_stall=%.3f vcd_stall=%.3f\n",x["cycles"]/hz/n,x["stall"]/hz/n,x["q_idle"]/hz/n,x["scoreboard"]/hz/n,x["vdw_stall"]/hz/n,x["vcd_stall"]/hz/n
  printf "  cache misses/step ic=%.0f uc=%.0f l2=%.0f\n",x["ic_miss"]/n,x["uc_miss"]/n,x["l2miss"]/n
  printf "  ARM samples=%d,%d,%d branches/step=%.0f br_miss/step=%.0f miss=%.4f%% ifetch=%.3f%% dep=%.3f%% i_miss=%.0f d_miss=%.0f\n", x["br_n"],x["dep_n"],x["cache_n"],x["branches"]/x["br_n"],x["br_miss"]/x["br_n"],100*x["br_miss"]/x["branches"],100*x["ifetch_stall"]/x["dep_cycles"],100*x["dep_stall"]/x["dep_cycles"],x["arm_i_miss"]/x["cache_n"],x["arm_d_miss"]/x["cache_n"]
}
