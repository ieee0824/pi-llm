"""直結NUCのGPU測定。引数を省くと、状態だけを確認して切断します。"""
import argparse
from datetime import datetime, timezone
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import session

PRESETS = {v: k for k, v in session.LIMITS.items()}
RUNS = session.ROOT / "build/nuc/igpu-session/runs"


def parse(argv):
    p = argparse.ArgumentParser(prog="NUC-GPU.command", description=__doc__,
                                epilog="例　./nuc/NUC-GPU.command 64 112 224 336")
    action = p.add_mutually_exclusive_group()
    action.add_argument("--check", action="store_true", help="MacのEFIと入力を確認。接続しない")
    action.add_argument("--report", nargs="*", type=Path, metavar="LOG",
                        help="保存ログを古い順に照合。ファイル省略時は収録した11回分。接続しない")
    action.add_argument("--boot", action="store_true", help="署名付き起動と入力の転送。最初に336で測る")
    action.add_argument("--finish", action="store_true", help="常駐版を終了。次回はNUCの電源を入れ直す")
    p.add_argument("--after", action="append", type=Path, default=[], help="前のログと続き番号を照合")
    p.add_argument("limits", type=int, choices=sorted(PRESETS), nargs="*", help="再起動せず順に試す上限")
    a = p.parse_args(argv)
    if a.limits and (a.finish or a.check) or len(a.limits) >= session.MAX:
        p.error("追加測定は1〜23件で、終了や事前確認との併用はできません。")
    if a.report is not None and a.limits:
        p.error("--report は保存ログの表示専用です。")
    if a.after and (a.boot or a.check or a.report is not None):
        p.error("--after は常駐版への再接続専用です。")
    a.attach = not (a.boot or a.check or a.report is not None)
    a.efi, a.sha256 = None, None
    a.timeout = 600 if a.boot else 120
    a.logs = []
    return a


def measurements(runs):
    if not runs:
        print("この記録には新しい測定はありません。")
        return
    print("出力層の中央値（ms）    1位置    2位置    3位置    4位置")
    cpu = [median(t) for t in zip(*(c for c, _, _ in runs[0][2][1:]))]
    print("CPU 4本  初回参照 " + " ".join(f"{t:8.3f}" for t in cpu))
    ratios = []
    for i, name, obs, *_ in runs:
        times = zip(*([solo[0], batch[2], batch[3], batch[4]] for _, solo, batch in obs[1:]))
        print(f"GPU {i:2}回  上限{session.LIMITS[name]:3} " + " ".join(f"{median(t):8.3f}" for t in times))
        ratios.extend(sum(solo) / batch[4] for _, solo, batch in obs[1:])
    print(f"GPUで4位置を一括計算すると、別々に計算した場合の{median(ratios):.2f}倍の速度です。")
    print(f"CPU参照と全{len(runs)*session.SCORES:,}得点がビット一致しました。")


def main(argv):
    a = parse(argv)
    if a.report is not None:
        paths = a.report or [session.HERE / f"board-13{x}.log" for x in "abc"]
        h = session.read_logs(paths)
        print(f"保存ログ{len(paths)}件を照合しました。NUCには接続していません。")
        if not a.report:
            print("収録した実機測定です。第11回は31分以上の切断後に再開しました。")
        measurements(h.runs)
        print(f"記録の最後は第{h.last}回です。現在の状態は引数なしで確認できます。")
        return
    if a.check:
        session.live(a, [])
        print("照合できました。NUCには接続していません。")
        return
    RUNS.mkdir(parents=True, exist_ok=True)
    name = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ.log")
    a.logs = [RUNS / name]
    if a.boot:
        print("初回はF10でPILLMを選びます。直結LANでEFIと出力層・4入力を送ります。")
    else:
        print("直結NUCの常駐版に再接続します。EFIや重みの再送はありません。")
    print("ログの保存先", a.logs[0], flush=True)
    h = session.live(a, [PRESETS[n] for n in a.limits], quiet=True)
    n = len(a.limits) + int(a.boot)
    if n:
        measurements(h.runs[-n:])
    if h.finished:
        print("終了応答を確認しました。NUCの電源を切れます。")
    elif h.last < session.MAX:
        print(f"完了{h.last}回。あと{session.MAX-h.last}回、再起動なしで測れます。")
        print("NUCに計測データを残して切断しました。次回の例　./nuc/NUC-GPU.command 336")
    else:
        print("測定上限に達しました。./nuc/NUC-GPU.command --finish で終了できます。")


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except KeyboardInterrupt:
        sys.exit("中断しました。次回は引数なしで完了回数を確認してください。")
    except TimeoutError:
        sys.exit("応答が途切れました。LANの接続を確認し、引数なしで完了回数を確認してください。")
    except (OSError, ValueError, KeyError) as e:
        if str(e) in ("too many requests", "the previous session is closed or has too few runs left"):
            sys.exit("残り回数が足りないか、既に終了しています。新しい測定は開始していません。")
        if str(e) == "missing or repeated connection":
            sys.exit("ログの続き番号が合いません。同じ起動のログを古い順に指定してください。")
        sys.exit(f"測定を中止しました（{e}）。再送せず、接続とログを確認してください。")
