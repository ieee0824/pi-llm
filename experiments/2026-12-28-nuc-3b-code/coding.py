"""Independent function prompts for timing only. No model output is executed."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
WORK = HERE.parents[1]/"build/nuc/3b-code"
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-attention"))
import unseen
from unseen import reserve

INPUTS = HERE/"inputs.json"
TASKS = [
    ("stable_tags_326(labels)", "文字列のリストlabelsを先頭から読み、前後の空白を取り除いて小文字に直す。空になった値と重複を省き、最初に出た順に新しい文字列のリストを返す。元のリストは変更しない。"),
    ("group_paths_573(paths)", "Group a list of nonempty relative file paths by their first directory. Use an empty string as the key for files without a slash. Return a dict of lists containing the original full paths in input order. Use '/' as the separator."),
    ("span_levels_864(values)", "整数のリストvaluesで同じ値が連続する区間をまとめる。各区間を値と連続回数のタプルで表し、左から順に並んだリストを返す。空の入力には空のリストを返す。"),
    ("compact_ranges_319(numbers)", "Given a sorted list of distinct integers, return a comma-separated string. Write each maximal run of consecutive numbers as its first and last numbers joined with '..'. Write isolated numbers once. An empty list yields an empty string."),
    ("choose_hosts_892(rows)", "引数rowsはホスト名の文字列と負でない応答時間の組のリスト。各ホストの最小応答時間を求め、その時間の昇順、同じ時間ならホスト名の辞書順で並べたホスト名のリストを返す。"),
    ("clip_words_624(text, limit)", "Return the longest prefix of whole words from text that fits in limit characters after whitespace is normalized to single spaces. The limit is a nonnegative integer. Return an empty string if the first word does not fit."),
    ("window_peaks_469(readings, width)", "整数のリストreadingsの連続したwidth個の要素の最大値を、開始位置を1ずつずらして順にリストにして返す。widthは正の整数で、要素数がwidth未満なら空のリストを返す。"),
    ("last_changes_752(before, after)", "Given two dictionaries from strings to integers, return a sorted list of keys which are added, removed, or mapped to different values. Do not modify the dictionaries or use external packages."),
]


def questions(tasks=TASKS):
    for i, (signature, task) in enumerate(tasks):
        if i%2:
            assert task.isascii()
            yield (f"Write a Python 3 function {signature}. {task} "
                   "Give only the function, without explanation or examples.")
        else:
            assert not task.isascii()
            yield (f"Python 3で関数 {signature} を実装してください。{task} "
                   "解説や使用例を付けず関数を1つだけ書いてください。")


if __name__ == "__main__":
    reserve.samples.validate_inputs(sys.modules[__name__], INPUTS, exclude_first=True,
        other_sets=(reserve.four_tasks, reserve.threshold_tasks, reserve.fresh, reserve, unseen))
