"""Recompute aggregate counts, simple flag budgets, and tensor-level upper bounds."""
import csv
from pathlib import Path

HERE=Path(__file__).resolve().parent


def main():
    rows=list(csv.DictReader((HERE/"screen.csv").open()))
    assert len(rows)==254*3
    keys={r["key"] for r in rows if r["key"]!="ALL"}
    assert len(keys)==253
    for name in ("2bit","3bit","best8"):
        parts={r["key"]: r for r in rows if r["key"]!="ALL" and r["form"]==name}
        assert set(parts)==keys
        total,=[r for r in rows if r["key"]=="ALL" and r["form"]==name]
        for r in [*parts.values(),total]:
            count,n,fit=[int(r[k]) for k in ("windows","exceptions","fit16")]
            assert 0<=fit<=count and 0<=n<=128*count
            assert 0<=int(r["p50"])<=int(r["p95"])<=128
            assert abs(n/(128*count)*100-float(r["pct_exceptions"]))<1e-7
            assert abs(fit/count*100-float(r["pct_fit16"]))<1e-7
            assert int(r["max_saved_bits"])==20*fit
            assert int(r["after_flag_bits"])==20*fit-count
        for k in ("windows","exceptions","fit16","max_saved_bits","after_flag_bits"):
            assert int(total[k])==sum(int(r[k]) for r in parts.values())
        assert 128*int(total["windows"])==3085697024
        print(name,"fit",total["pct_fit16"],"after_flag_B",int(total["after_flag_bits"])/8)
        if name=="3bit":
            good=[r for r in parts.values() if int(r["after_flag_bits"])>0]
            print("positive_matrices",len(good),"optimistic_B",sum(int(r["after_flag_bits"]) for r in good)/8)
            for r in sorted(good,key=lambda r:-float(r["pct_fit16"])):
                print(r["key"],r["fit16"],r["windows"],r["pct_fit16"])
    print("PASS")


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    main()
