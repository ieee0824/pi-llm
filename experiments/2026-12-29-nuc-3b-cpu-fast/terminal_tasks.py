"""Final independent prompts. We never execute generated programs."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
RIVALS = HERE.parent/"2026-12-29-nuc-3b-cpu-rivals"
sys.path.insert(0, str(RIVALS))
import rival_tasks
from rival_tasks import core, require, fingerprint, known_training


FINAL = [
    ("valid_streaks(times, limit)", "昇順の整数のリストで、隣り合う時刻の差が常にlimit以下になる連続部分の最大要素数を返す。同じ時刻が複数あってよい。空なら0。limitは非負。"),
    ("render_board(width, height, points)", "Return a list of height strings of length width. Mark each integer point (x, y) with X and all other cells with dots. The origin is at top left. Ignore points outside the board."),
    ("first_repeat_after(names, gap)", "同じ名前の2つの出現の添字の差がgap以上となる最初の時点の名前を返す。該当がなければNone。gapは正の整数。"),
    ("audit_stock(stock, sold)", "Given a dict of item counts and a list of sales as (item, count), return a new stock dict. Reject a sale entirely if it would give negative stock. Do not add unknown items."),
    ("balanced_teas(prices, budget)", "非負の整数のリストpricesから異なる2つの添字を選ぶ。予算budget以内で最大の合計金額を返す。どの組も買えなければNone。"),
    ("word_edges(words)", "For every nonempty string keep its first and last characters as a pair. Return the most frequent pair, preferring the lexicographically smallest pair on ties, or None."),
    ("join_ranges(events, tolerance)", "時刻順に整列された重複しない半開区間のリストで、区間の間隔がtolerance以下なら連結する。連結後の半開区間をタプルのリストで返す。"),
    ("score_teams(games)", "Each game gives a home team, away team, home score and away score. Return team names ordered by points descending then name ascending. A win earns three points, a tie one each, and a loss none.")
]

# Additional out-of-template prompts run only after freezing the same client.
FREE = [
    "Pythonで、文字列の中の半角数字のかたまりごとに値を1増やして返す関数を書いて。元の桁数に満たない場合は先頭の0を残して。標準ライブラリのみ。",
    "Write a short TypeScript function that takes readonly arrays of strings and returns their intersection in the order of the first array, without duplicates. Do not change the arguments.",
    "Goで、最大12件の最近使ったファイル名をスライスに保つ関数を書いて。既存の名前を使ったら先頭に戻し、新しい名前も先頭に加えてください。",
    "In Python, implement a function to remove lines consisting of whitespace only, preserving every other line including original line terminators. No imports.",
    "JavaScriptで数値のリストを受け取り、1回だけ出現する値の合計を返す関数を書いて。入力が空なら0を返してください。",
    "Implement a Rust function that accepts a string slice and returns a vector of byte offsets of all nonempty lines. Use only standard library types and handle a final line without a newline.",
    "Python で日付ごとのエラー件数を数えたい。各行は年月日、時刻、ログレベル、メッセージの順で空白区切りです。ERROR の行だけを数え、日付をキーにした辞書で返してください。",
    "Write a Python function to find a missing positive integer. Given an unsorted list of integers with duplicates, return the smallest positive value not in the list. Avoid sorting and don't mutate the list."
]


def cases(stage):
    if stage in ("warm","coding","history"):
        return core.inputs(stage)
    require(stage in ("final","free"),"unknown set")
    qs=list(core.coding.questions(FINAL)) if stage=="final" else FREE
    require(len(set(qs))==8 and all(q.strip()==q and "\n" not in q for q in qs),"task list")
    return [(i,q,[]) for i,q in enumerate(qs,1)],192,{}


def exclusions(stage, final=None):
    known=rival_tasks.excluded("factors")
    rival_tasks.add_receipt(known,RIVALS/"runs/factorstx29/observations.jsonl")
    rival_tasks.add_receipt(known,RIVALS/"runs/coreconfirm30/observations.jsonl")
    require(len(known)==78,"previous evaluations")
    if stage=="free":
        require(final and len(final)==8,"final evaluations missing")
        known.update(final)
        require(len(known)==86,"final evaluations overlap")
    return known,known_training()
