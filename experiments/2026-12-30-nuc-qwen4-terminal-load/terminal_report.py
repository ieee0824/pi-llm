"""Replay the actual terminal protocol. No new requests are sent."""
import argparse
from pathlib import Path
from statistics import median
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import terminal_load as t
from terminal_load import require, KEYS, BLOCKS
from audit_prompts import verify


def describe(values, digits=3):
    return (f"{median(values):.{digits}f} "
            f"[{min(values):.{digits}f}, {max(values):.{digits}f}]")


def ten(samples):
    return len(samples)==BLOCKS and median(samples)>=10 and sum(x>=10 for x in samples)>=3


def compare(before, after):
    require(len(before)==len(after)==BLOCKS,"not all pairs")
    up=sum(x>y for x,y in zip(before,after,strict=True))
    down=sum(x<y for x,y in zip(before,after,strict=True))
    ratio=median(before)/median(after)
    return 100*(ratio-1), up, ratio>=1.02 and up>=3, ratio<=0.98 and down>=3


def matrix(rows):
    labels=[(r["turn"],r["slot"],r["case"]) for r in rows]
    require(labels==list(t.schedule())[1:], "unexpected order")
    return {(key,pair):[r["tps"] for r in rows if r["case"]==key and
                         (r["slot"]+1)//2==pair] for key in KEYS for pair in (1,2,3)}


def report(root,raw=False):
    refs,peak=verify(root,raw=raw)
    rows=t.validate(root/"terminal",refs)
    groups=matrix(rows)
    gap=[r["gap"] for r in rows if r["slot"]==1]
    other=[r["gap"] for r in rows if r["slot"]>1]
    contrasts={k:compare(groups[k,1],groups[k,3]) for k in KEYS}
    print("# 通常のターミナルで2問を交互に6件ずつ処理\n")
    print(f"NUC11PAHi3、Qwen4-35B-A3B Q4_K_M、版 p、{t.BEST}、4論理CPU、mix4、"
          "共通16位置を再利用。各組の最初にだけ60秒間リクエストを止める。"
          "各問で先頭の受信後に表示したトークン数を、最後の予測受信までの秒数で割った。"
          "停止は時間だけに含める。")
    print(f"\n[事前照合](results/audit/wire.log)は両方式で得点・経路が一致。"
          f"CPU保護最長 {peak:.3f} μs。C（Python）は {len(refs['counts']['input'])} 入力、"
          f"{len(refs['counts']['tokens'])} 予測、B（日本語）は {len(refs['books']['input'])} 入力、"
          f"{len(refs['books']['tokens'])} 予測。通常の対話では得点全件の送信を要求せず、"
          "全予測の上位2件のIDと得点ビット、停止、CPU状態を検査した。")
    print("\n## 組の中での変化\n")
    print("表示 tok/s の中央値 [最小, 最大]。各問につき各区間4件。")
    print("\n|質問|1〜2件目|3〜4件目|5〜6件目|最初と最後の差|最初の勝数|")
    print("|---|---:|---:|---:|---:|---:|")
    for k in KEYS:
        delta,wins,*_=contrasts[k]
        print(f"|{k}|"+"|".join(describe(groups[k,idx]) for idx in (1,2,3))+
              f"|{delta:+.2f}%|{wins}/4|")
    verdict="支持" if all(v[2] for v in contrasts.values()) else (
        "反証" if all(v[3] for v in contrasts.values()) else "保留")
    print(f"\n各問2%以上かつ3勝以上の事前基準で、直前の負荷に関する仮説の判定は{verdict}。")
    for pair,label in ((1,"1〜2件目"),(3,"5〜6件目")):
        passed=all(ten(groups[k,pair]) for k in KEYS)
        print(f"\n{label}で両問10表示 tok/s は"+("達成。" if passed else "未達。")+
              "10以上の回数は"+"、".join(f"{k} {sum(x>=10 for x in groups[k,pair])}/4"
                                         for k in KEYS)+"。")
    print("\n## 全24件の実測\n")
    print("各欄は質問と表示 tok/s。リンク先は得点要求を切った実際の通信記録。"
          "所要秒は1件目開始から6件目の後処理終了までで、入力処理と毎回の接続を含む。")
    print("\n|組|直前休止 秒|1|2|3|4|5|6|所要秒|")
    print("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
    for n in range(1,BLOCKS+1):
        tests=[r for r in rows if r["turn"]==n]
        values=[f'[{r["case"][0].upper()} {r["tps"]:.3f}](results/terminal/block{n}-{r["slot"]}.log)'
                for r in tests]
        print(f'|{n}|{tests[0]["gap"]:.3f}|'+"|".join(values)+
              f'|{tests[-1]["end"]-tests[0]["start"]:.3f}|')
    speeds=[r["tps"] for r in rows]
    print(f'\n全{len(rows)}件の継続生成は {describe(speeds)} 表示 tok/s、'
          f'10以上は{sum(x>=10 for x in speeds)}件。'
          f'生成要求から先頭予測の受信までは {describe([r["first_s"] for r in rows])} 秒。'
          '先頭予測までの時間に質問文の符号化や接続、設定確認は含まない。')
    elapsed=rows[-1]["end"]-rows[0]["start"]+gap[0]
    total=sum(r["visible"] for r in rows)
    active=elapsed-sum(gap)
    print(f"\n各処理の間隔は組の先頭で {describe(gap,3)} 秒、組内で {describe(other,4)} 秒。"
          f"4組の処理時間は計{active:.3f}秒で {total/active:.3f} 表示 tok/s。"
          f"4回の休止計{sum(gap):.3f}秒を含め、全{total:,}表示に{elapsed:.3f}秒、"
          f"全時間あたり {total/elapsed:.3f} 表示 tok/s。"
          "この値には入力や接続を含む。待ち時間は実験の条件であり対話の既定には加えない。")
    print("\n[各予測の受信時刻とID](results/terminal/runs.jsonl)。組0は共通部の作成用で除外。")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("root",type=Path,nargs="?",default=HERE/"results")
    p.add_argument("--raw",action="store_true")
    args=p.parse_args()
    report(args.root,args.raw)
