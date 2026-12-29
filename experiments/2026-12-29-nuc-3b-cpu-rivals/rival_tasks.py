"""Independent tasks. Lock all comparisons on each set before first use."""
import hashlib
import json
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-3b-body-pair"))
import body_run as core
from body_run import require

TASKS={
    "confirm":[
        ("clip_fares_462(rides, daily_cap)", "正の運賃のリストを受け取り、その日ここまでの支払い合計がdaily_capを超えないように各回の支払い額をリストで返す。上限は非負整数。"),
        ("collapse_marks_719(text, marks)", "Within each run of characters from the set marks keep only the last character, leaving other text unchanged."),
        ("last_relay_359(route, closed)", "経路に並ぶ駅名のうち、集合closedに含まれず、直後の駅がclosedに含まれるものの最後の添字を返す。なければNone。"),
        ("nearest_swatch_854(rgb, palette)", "Given a list of RGB triples return the index with smallest squared distance to rgb. Break ties by lower index and return None for an empty list."),
        ("move_ticket_283(queue, name, shift)", "名前のリストでnameの最初の出現をshift個だけ右へ移したコピーを返す。負なら左へ。両端を超える場合は端まで。なければコピーをそのまま返す。"),
        ("pair_balances_571(accounts)", "Each account maps to a list of signed transfers. Return a sorted list of distinct pairs of account names whose total balances add up to zero, smaller name first."),
        ("shadow_map_927(heights)", "左から日が当たり、左側に自分以上の高さがあると日陰になる。高さの配列から日陰ならTrueの日陰判定リストを返す。"),
        ("unquoted_tabs_168(line)", "Replace tabs outside double quotes with one space. Inside double quotes leave every character intact. Assume quotes alternate and are never escaped.")
    ],
    "replicate":[
        ("quiet_spans_694(levels, threshold)", "数値のリストでthreshold未満の連続区間を開始添字と終了直後の添字の組にして、左から順にすべて返す。"),
        ("return_parcels_287(log)", "Each pair contains a tracking code and a boolean indicating a return. Count codes whose last event was a return. Codes may occur repeatedly."),
        ("bake_batches_453(orders, trays)", "同じ種類の菓子を一度にtrays個まで焼ける。種類名をキーに注文個数を持つ辞書から、種類を混ぜずに全て焼く最小回数を返す。traysは正。"),
        ("cycle_lamps_823(lamps, switches)", "Copy a list of booleans and toggle the entries at the given indices, wrapping around in either direction. Empty lamps should return an empty list."),
        ("outer_cells_319(rows)", "長方形の二次元配列の外周にある要素を、元の行と列の順に重複した位置なしで列挙する。空、一列、一行にも対応する。"),
        ("rejoin_hyphens_976(lines)", "Join lines by spaces, except when a line ends in a hyphen, in which case drop that hyphen and join directly to the following line. Leave the final line intact."),
        ("voltage_gaps_741(values, max_jump)", "隣り合う測定値の差の絶対値がmax_jumpを超える場合に区切り、各区間をリストにしたリストを返す。空入力なら空リスト。"),
        ("first_showing_532(schedule, titles)", "Given pairs of a minute and a movie title, return a dict mapping each title requested to its earliest minute or None, regardless of input order.")
    ],
    "factors":[
        ("split_ledger_578(entries, balance)", "残高balanceに整数のリストentriesを順に加える。残高が負になる取引だけを飛ばし、最後の残高と飛ばした添字のリストを組にして返す。"),
        ("zip_notes_457(notes, authors)", "Interleave two lists of strings, starting with the first list. Append any remaining strings and return a new list with all blank entries removed. Keep original whitespace for other entries."),
        ("wrap_shelf_193(widths, capacity)", "本を並び順のまま棚に入れ、次の本が入らなければ新しい棚に移る。使った各棚の残り幅を返す。空なら空リスト。幅が容量を超える本はない。"),
        ("minutes_free_862(busy, end)", "Find the number of whole unused minutes in [0, end). Busy intervals are half-open integer pairs and may be unsorted, overlapping or outside the range."),
        ("mask_badges_741(names, forbidden)", "英字の名札リストで、大文字小文字を無視して集合forbiddenのどれかに一致した名札を同じ長さの * に置換したリストを作る。"),
        ("low_tide_304(days)", "Given daily heights, return the earliest index with maximum drop from any previous day. If no drop is positive return None."),
        ("layer_totals_962(tree)", "整数かリストの入れ子を受け取り、深さごとの整数の合計を辞書で返す。根は深さ0、整数がない深さは含めない。"),
        ("route_passes_685(stops, tickets)", "Each ticket is a pair of stops. Return the count of tickets whose first stop occurs strictly earlier than the second on the route. The route can visit stops multiple times.")
    ],
    "coreconfirm":[
        ("overtime_pay_572(minutes, rate)", "日ごとの実働時間を分で受け取り、合計の給料を返す。1日480分を超える分は1分単価rateの1.25倍、それ以外はrateで計算する。"),
        ("place_racks_246(labels, capacity)", "Split a list of strings into consecutive groups with at most capacity items. Pad the final group with None. A positive capacity is guaranteed. Return an empty list for no labels."),
        ("pinned_colors_819(colors, pinned)", "文字列の配列のうち添字の集合pinnedに入っている要素の位置を変えずに、ほかだけを辞書順にして新しい配列を返す。"),
        ("first_gap_672(text, alphabet)", "Find the first letter of alphabet which never appears in text, ignoring case. Return it in the case given in alphabet. If no letter is absent return None."),
        ("borrow_limit_539(events, stock)", "貸出を正、返却を負の整数で表す。すべてのイベントを順に処理したとき残数が初めて負になる添字を返す。負にならなければNone。"),
        ("max_turn_903(points)", "Find the index of the internal point with largest absolute change of slope in a sequence of y values at unit spacing. Prefer earlier indices and return None for fewer than three points."),
        ("swap_endings_305(names, suffix)", "拡張子のついたファイル名の末尾のドットより後をsuffixで入れ替えたリストを返す。ドットが先頭だけの場合や存在しない場合は変更しない。"),
        ("two_checks_817(rows)", "Given pairs of a username and a status return usernames that have two adjacent passes in their own history. The pass status is 'ok'. Return each name once in sorted order.")
    ]
}


def fingerprint(ids):
    return hashlib.sha256(" ".join(map(str,ids)).encode()).hexdigest()


def training_ids(original,python):
    rows=set()
    for path,n in [(original,320),(python,512)]:
        group=json.loads(path.read_bytes())[1:]
        require(len(group)==n and all(group),"training count")
        rows.update(map(fingerprint,group))
    require(len(rows)==832,"training duplicate")
    return "".join(s+"\n" for s in sorted(rows))


def known_training():
    s=(HERE/"train.sha256").read_text().splitlines()
    require(len(set(s))==832 and all(len(bytes.fromhex(k))==32 for k in s),"training manifest")
    return set(s)


def add_receipt(known,path):
    with path.open() as f:
        for _ in range(8):
            known.add(tuple(map(int,json.loads(next(f))["wire"][0].split()[1:])))


def excluded(stage):
    known=core.known_ids()
    known.update(tuple(ids) for _,_,ids in core.cross.m.question_set("policy")[0])
    add_receipt(known,core.HERE/"runs/confirm26/observations.jsonl")
    prior=list(TASKS).index(stage)
    for folder in ("confirm27","replicate27","factorstx29")[:prior]:
        add_receipt(known,HERE/"runs"/folder/"observations.jsonl")
    require(len(known)==46+8*prior,"previous sets")
    return known


def independent(stage):
    if stage=="policy":
        return core.cross.m.question_set(stage)
    stems=[sig.split("(")[0] for part in TASKS.values() for sig,_ in part]
    require(len(set(stems))==8*len(TASKS),"function names")
    qs=list(core.coding.questions(TASKS[stage]))
    require(len(set(qs))==8,"duplicate question")
    return [(i,q,[]) for i,q in enumerate(qs,1)],192,{}
