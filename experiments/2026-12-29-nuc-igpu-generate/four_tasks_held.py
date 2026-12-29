"""New timing prompts frozen before the first held-out run. No model output is executed."""
TASKS = [
    ("mark_turns_714(points)", "整数の列pointsの要素のうち両隣の値より厳密に大きいか小さい位置を0始まりの添字のリストで返す。両端は含めない。"),
    ("split_balances_608(payments)", "Given a list of (name, integer) pairs, return two dictionaries of net totals, first the positive totals and then the negative totals. Omit names with zero balance."),
    ("trim_frame_237(grid)", "長方形の文字列リストgridの外側から、ピリオドだけの行と列をすべて取り除く。残る長方形を新しい文字列リストとして返す。何も残らない場合は空リストとする。"),
    ("rotated_rows_593(rows, steps)", "Return new lists, with row number i rotated right by i times steps positions. Rows can be empty or different lengths, indices start at zero, and steps can be negative."),
    ("count_labels_821(items, k)", "文字列リストitemsからk回以上出現した値を取り出し、出現数の降順、同数なら初出順に値だけをリストにして返す。kは正の整数。"),
    ("odd_mirror_149(text)", "Return the shortest palindrome formed by appending characters to the right of the given string. Preserve case and whitespace. The empty string is allowed."),
    ("fold_ticks_463(ticks, gap)", "整数の昇順リストticksを隣接する値の差がgapを超える箇所で分割し、各区間の先頭、末尾、個数のタプルをリストで返す。gapは非負。空リストも扱う。"),
    ("merge_notes_958(left, right)", "Each argument maps string keys to lists of strings. Return a new dict containing the union of keys. For each key interleave the two lists starting on the left, then include any remaining elements."),
]
