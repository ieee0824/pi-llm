"""Independent prompts for confirmation only. Do not run generated programs."""
TASKS = [
    ("first_free_run_362(busy, n, length)", "0以上n未満の整数のうち、集合busyに含まれない連続したlength個の最初の区間の開始位置を返す。なければNone。lengthは正の整数。"),
    ("stable_buckets_745(words, sizes)", "For each string in words find the first limit in sorted sizes at least as large as its length. Return the lists for each limit and one final overflow list, keeping input order."),
    ("diagonal_totals_218(grid)", "長方形の整数行列を左上から右下まで、行と列の添字の和が等しい対角線ごとに合計したリストを返す。空行列も扱う。"),
    ("match_receipts_496(expected, paid)", "Given two lists of integer amounts return, for each expected amount, the index of its first as yet unused equal item in paid, or None if no such item is left."),
    ("expand_slots_937(schedule, step)", "整数の組(start, end)のリストと正の整数stepを受け取り、各区間をstartからstep刻みでend未満まで展開し、重複を除いた昇順のリストを返す。"),
    ("suffix_columns_304(lines)", "Find the length of the longest common suffix of all strings in lines. Ignore trailing newlines only. Return zero for an empty list."),
    ("next_shelf_681(boxes, capacity)", "正の整数の箱の幅を順に足し、次の箱を入れるとcapacityを超えるときだけ新しい棚に移る。各棚の空き幅を順に返す。箱が大きすぎるときはValueError。"),
    ("dedup_links_852(edges)", "Return the first occurrence of each undirected edge in a list of string pairs. Preserve each retained pair's orientation, discard self loops, and keep the input order."),
]
