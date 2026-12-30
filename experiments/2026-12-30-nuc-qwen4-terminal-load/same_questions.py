"""Reuse the earlier sustained questions in the terminal. Offline unless --run."""
import argparse
from pathlib import Path
from statistics import median
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import terminal_load as t
from terminal_report import describe, ten
from audit_prompts import upstream, require, BEST, q8

previous=upstream.past
KEYS=("buckets","cycling")


def schedule():
    for turn in range(1,5):
        order=KEYS if turn in (1,4) else KEYS[::-1]
        for slot,key in enumerate(order,1):
            yield turn,slot,key


def controls():
    require(tuple(previous.CASES)==KEYS,"previous input names changed")
    root=previous.HERE/"results"
    refs={}
    rates={}
    for key in KEYS:
        require(previous.run(root,key)["chosen"]==BEST,"unexpected earlier selection")
        same=[r for r in q8.read_rows(root/key) if r["case"]==key and r["mode"]==BEST]
        ref,=[r for r in same if r["audit"]]
        refs[key]=ref
        rates[key]=[t.timing(r)["tps"] for r in same if not r["audit"]]
        require(len(rates[key])==4 and len(ref["tokens"])==128 and not ref["eog"],
                "previous study changed")
    return refs,rates


def validate(root,refs):
    rows=q8.read_rows(root)
    require(len(rows)==8,"missing terminal requests")
    for i,(r,item) in enumerate(zip(rows,schedule(),strict=True)):
        values=t.check_response(r,refs[item[-1]],item)
        t.replay(root/f"block{r['turn']}-{r['slot']}.log",r)
        gap=r["start"]-rows[i-1]["end"] if i else 0.
        require(0<=gap<t.REST,"unexpected pause")
        r.update(values,gap=gap)
    return rows


def measure(root,*,live=False):
    refs,rates=controls()
    dest=root/"same"
    if live:
        # Only after the four pre-registered blocks have finished.
        t.measure(root,raw=True)
        pieces=t.terminal.vocabulary()
        dest.mkdir()
        for item in schedule():
            t.run_one(dest,refs[item[-1]],pieces,item,None,cases=previous.CASES)
    return validate(dest,refs),rates


def report(rows,rates):
    print("# 以前の2問を通常の対話で続けて8件処理\n")
    print("補足の再確認。以前の[質問](../2026-12-30-nuc-qwen4-sustained/questions.json)と"
          "選抜した方式を使う。1問ごとに接続、共通16位置を復元。"
          "先頭得点の送信、計算方式の切り替え、意図的な休止なし。"
          "継続表示 tok/s は最初の予測の受信後から最後の受信までの127表示で測定。"
          "中央値 [最小, 最大] と各回の速度を示す。")
    print("\n|問題|以前の比較での高速版|今回の対話|10以上|初回 秒|各回の対話 tok/s|")
    print("|---|---:|---:|---:|---:|---|")
    checks=[]
    for key in KEYS:
        group=[r for r in rows if r["case"]==key]
        speeds=[r["tps"] for r in group]
        checks.append(ten(speeds))
        series="、".join(f'[{r["tps"]:.3f}](results/same/block{r["turn"]}-{r["slot"]}.log)'
                        for r in group)
        print(f'|{key}|{describe(rates[key])}|{describe(speeds)}|'
              f'{sum(v>=10 for v in speeds)}/4|{median(r["first_s"] for r in group):.3f}|{series}|')
    elapsed=rows[-1]["end"]-rows[0]["start"]
    total=sum(r["visible"] for r in rows)
    print("\n両問での基準は"+("達成。" if all(checks) else "未達。")+
          f'合計{total:,}表示。連続8件の最初の開始から最後の完了まで{elapsed:.3f}秒、'
          f'接続や入力を含む全体では {total/elapsed:.3f} 表示 tok/s。'
          f'前の処理の完了から次の開始まで最大{max(r["gap"] for r in rows):.4f}秒。')
    print("\n[各トークンの受信時刻とID](results/same/runs.jsonl)。"
          "既出の2問の上位2件のID・得点ビット、停止判定は以前の詳細検査と一致。"
          "時刻、直前の負荷、診断要求、再接続などの条件は以前と異なる。"
          "同じ方式の再確認なので前回との差は高速化率に加えない。")


def diagnostics(root):
    """Check whether a speed difference is visible inside the profiled CPU work too."""
    t.verify(root)
    print("\n## 詳細検査を有効にしたときのNUC内部の時間\n")
    print("追加観察。両方の測定で入力94、上限128だった日本語の2問。"
          "各1回、いずれも詳細な得点と経路の検査、先頭得点の転送を含む。"
          "計算時間はNUC上で測った先頭予測を除く1位置あたりのms。"
          "各内訳は全体に含まれる。通常対話の速度の集計には使わない。")
    print("\n|質問|方式|全体|Q8|BF16|選択専門家|詳細検査時の表示 tok/s|")
    print("|---|---|---:|---:|---:|---:|---:|")
    for folder,key in ((previous.HERE/"results"/"cycling","cycling"),(root/"audit","books")):
        rows=[r for r in q8.read_rows(folder) if r["case"]==key and r["audit"]]
        require([r["mode"] for r in rows]==[previous.d.BASE,BEST],"different audit modes")
        for r in rows:
            require(len(r["input"])==94 and len(r["tokens"])==128 and not r["eog"]
                    and r["skipped"]==16, "different audit lengths")
            m=previous.d.metrics(r)
            values=[m[key] for key in ("tail_model_ms","post_q8_ms","post_bf16_ms",
                                      "post_grouped_ms")]
            values.append(t.timing(r)["tps"])
            print(f'|{key}|{r["mode"]}|'+"|".join(f"{x:.3f}" for x in values)+"|")
    print("\n[自転車教室](../2026-12-30-nuc-qwen4-sustained/results/cycling/runs.jsonl)"
          "・[読書会](results/audit/runs.jsonl)。"
          "異なる時点・異なる質問での観察で、周波数や発熱の測定はない。")


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("root",type=Path,nargs="?",default=HERE/"results")
    p.add_argument("--run",action="store_true")
    args=p.parse_args()
    require(not args.run or args.root.resolve()!=(HERE/"results").resolve(),
            "use the separate hardware measurement directory")
    report(*measure(args.root,live=args.run))
    diagnostics(args.root)
