#!/bin/bash
# Compare the selected routines in every possible H3d/H3e binary.  The
# saved-only path validates the inventory without requiring the ELF files.
set -euo pipefail
cd "$(dirname "$0")/../.."
p=experiments/2026-12-26-qwen-15tps-plan
vlist=(joinadd joinaddr joinpass joinpassr jointurn jointurnr)
case ${1:-} in
    --saved)
        awk '
            BEGIN {
                bytes["qw_copy_checked"]=80; bytes["qw_mul_checked"]=120
                bytes["qw_interleave2"]=92; bytes["qw_add_checked"]=120
                bytes["qw_gate_run"]=336; bytes["qw_pack_row"]=1272; bytes["qw_bridge_o"]=552
                split("staged3 passo2 passadd2 turnadd2 joinadd joinaddr joinpass joinpassr jointurn jointurnr", v)
                for(i in v) {
                    name=v[i]
                    for(f in bytes) {
                        if(f=="qw_gate_run" || f=="qw_pack_row") { if(name!="staged3") continue }
                        if(f=="qw_add_checked" && name~/^(staged3|passo2|joinpassr?)$/) continue
                        if(f=="qw_bridge_o" && name~/^(staged3|.*turn.*)$/) continue
                        need[name,f]=1
                    }
                }
            }
            NF!=5 || !need[$1,$3] || $4!=bytes[$3] || length($5)!=64 || $5~/[^a-f0-9]/ {exit 1}
            ($3 in digest) && digest[$3]!=$5 {exit 1}
            {digest[$3]=$5;delete need[$1,$3]}
            END {for(i in need) exit 1}
        ' "$p/tables/combined-code.tsv"
        awk '
            BEGIN {
                split("joinadd joinaddr joinpass joinpassr jointurn jointurnr", v)
                split("hal_q_cross hal_q_attention q_rank_run hal_q_map hal_q_gather", f)
                for(i in v) for(j in f) need[v[i],f[j]]=1
            }
            NR==1 {next}
            NF!=6 || !need[$1,$2] || $3!=0 || $4!=4 || $5!=0 || $6!=16 {exit 1}
            {delete need[$1,$2]}
            END {for(i in need) exit 1}
        ' "$p/tables/combined-fill.tsv" ;;
    "")
        {
            bash "$p/arm-match.sh" staged3 fetch128:qw_copy_checked,qw_mul_checked \
                lines64:qw_interleave2 old:qw_gate_run,qw_pack_row
            for v in passo2 passadd2 turnadd2 joinpass joinpassr joinadd joinaddr jointurn jointurnr;do
                refs=(staged3:qw_mul_checked,qw_copy_checked,qw_interleave2)
                case $v in passo2|joinpass*) ;; *) refs+=(addboth:qw_add_checked) ;; esac
                case $v in *turn*) ;; *) refs+=(bridge:qw_bridge_o) ;; esac
                bash "$p/arm-match.sh" "$v" "${refs[@]}"
            done
        } | cmp - "$p/tables/combined-code.tsv"
        bash "$p/fill-code.sh" "${vlist[@]}" | cmp - "$p/tables/combined-fill.tsv"
        bash "$p/linked.sh" --saved ;;
    *) exit 2 ;;
esac
