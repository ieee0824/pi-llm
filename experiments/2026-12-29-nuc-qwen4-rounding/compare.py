"""Report all development variants, including failed comparisons."""
import csv
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent.parent / '2026-12-29-nuc-qwen-moe'))
from measure import comparison,read_result

def run(folder):
    columns=["variant","case","cosine","max_abs","top1","ids","identical_logits",
             "same_top_two_bits","first_pass","sha256"]
    writer=csv.DictWriter(sys.stdout,fieldnames=columns,lineterminator="\n")
    writer.writeheader()
    refs={tag: read_result(folder/("ref-"+tag)) for tag in ["s1","n1","m1"]}
    for variant in "ABCDEFGHI":
        for tag,ref in refs.items():
            prefix='rust-' if variant=='A' else 'rust-'+variant+'-'
            cur=read_result(folder/(prefix+tag))
            row=comparison(ref,cur)
            row.update(variant=variant,ids=" ".join(str(t[0]) for t in cur[0]["tokens"]),
                       top1=ref[0]["tokens"][0][0]==cur[0]["tokens"][0][0],sha256=cur[0]["sha256"])
            writer.writerow({k:row[k] for k in columns})

if __name__=="__main__":
    run(Path(sys.argv[1]))
