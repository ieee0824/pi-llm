"""Generated training prompts only, no evaluation prompts or responses as features."""
from hashlib import sha256
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
# Each line specifies a function stem, arguments, and a Japanese and English task.
FAMILIES = """
pick|{x}|整数列から{m}の倍数を残し、各要素を{b}倍してリストで返す。|Keep multiples of {m} from the integer sequence and multiply them by {b}. Return a list.
hist|{x}|文字列を大文字小文字を区別せず数えて、出現が{m}回以上のものと回数の辞書を返す。|Count strings ignoring case and return a dict of those occurring at least {m} times and their counts.
fold|{x}|文字列のリストの空白を整え、長さが{m}以上のものを{sep}でつなぐ。|Strip each string in the list. Join strings of length at least {m} with {sep}.
rotate|{x}, n|リストを左にn+{b}だけ循環シフトしたコピーを返す。空入力に対応する。|Return a copy of the list rotated left n+{b} places. Support empty input.
tally|{x}|文字列と数値のペア列から名前別合計を求め、合計が{b}より大きい名前を辞書順で返す。|Sum scores by name in a sequence of name and number pairs. Return sorted names with total above {b}.
find|{x}, key|keyがリストに連続で少なくとも{m}回現れる位置を全て列挙する。重なりを含める。|Return every start index of at least {m} consecutive copies of key in the list. Include overlaps.
windows|{x}|数列を長さ{m}の窓で{b}個ずつ進め、完全な窓ごとの合計をリストにして返す。|Slide a window of size {m} by {b} over a numeric list. Return the sum of each complete window in a list.
unpack|text|文字列を{sep}で分割し、符号を含む十進整数だけをリストにする。不正な項目は無視する。|Split text on {sep}. Parse signed decimal integers into a list, skipping invalid items.
reduce|{x}|整数のリストから重複する要素を全て除いた後、{b}番目以降を返す。|Discard all repeated values from this integer list. Return elements from index {b} of the result onwards.
clamp|{x}, lo, hi|整数をloからhiに制限して新しいリストにする。ただし{m}だけは変更しない。|Return a new list clamping each integer to lo through hi, except {m}, which must stay unchanged.
index|{x}|空白で区切られた単語からなる行のリストを読み、長さ{m}以上の単語ごとに、それが現れた行番号の集合を返す。|Given lines of space separated words, map each word of length at least {m} to its set of line indices.
merge|a, b|2つの辞書をマージしたコピーを作り、共通キーは値の差が{m}未満なら大きい方、それ以外は小さい方を採用する。|Merge two dictionaries into a copy. For common keys choose the larger value if their absolute difference is below {m} and the smaller otherwise.
rank|{x}|名前と得点の組を読み、{m}位までの名前を得点降順、同点は名前昇順に返す。|Read pairs of names and scores. Return the first {m} names ordered by descending score, then ascending name.
diff|{x}|隣り合う要素の差をリストにして返す。ただし差の絶対値が{m}未満なら0にする。|Return a list of successive differences, replacing differences of absolute value below {m} by zero.
count|text|文中の英字を小文字にして{m}文字ずつ連続する各部分文字列の個数を辞書で返す。|Keep letters in text, lowercase them, and return a dict of counts for each substring of length {m}.
zipper|a, b|2つの長さの異なるリストから{m}個ずつ交互に取り、余りも含めて返す。|Interleave two lists of different lengths, taking blocks of {m}. Include leftovers.
normalize|text|文字列内で連続する空白を1個の{sep}に置き換え、前後の空白は削除する。|Replace each internal run of whitespace by a single {sep} after stripping leading and trailing whitespace.
select|{x}|各辞書にpriceとqtyがある。合計金額が{m}以上の辞書だけをprice昇順に返す。|Each dictionary has price and qty. Keep those with total cost at least {m} and sort by price.
partition|{x}|整数のリストを{m}で割った余りごとに整理した辞書にする。|Group a list of integers by remainder modulo {m}, producing a dictionary of lists.
ranges|a, b|整数の半開区間のペアa,bの共通部分にある{m}の倍数を昇順にリストで返す。|List sorted multiples of {m} in the intersection of two half-open integer intervals a and b.
format|{x}|非負整数を{m}桁以上の0埋め文字列にし、{sep}区切りで返す。|Zero pad nonnegative integers to at least {m} digits and return them separated by {sep}.
score|{x}|正の数の合計から負の数の個数の{b}倍を引く。Noneは無視する。|Return the sum of positive values minus {b} times the number of negative values. Ignore None.
invert|{x}|名前から番号への辞書を受け取り、{m}より大きい各番号について名前のソート済みリストを返す。|Invert the name to number mapping. Map each number over {m} to its sorted list of names.
strip|{x}|各行の{sep}から後をコメントとして取り除き、空でない行を前後空白なしで返す。|Strip comments starting with {sep} from lines. Return the nonempty trimmed lines.
bucket|{x}|文字列を先頭{m}文字でまとめ、各グループ内で重複を除きソートする。|Group strings by their first {m} characters. Within each group sort them and remove duplicates.
sample|{x}|リストからインデックスが{m}の倍数の要素を取って逆順に返す。|Select items whose indices are multiples of {m} from the list and return them in reverse order.
reshape|{x}|1次元リストを{m}列の2次元リストにして、足りない場所を{b}で埋める。|Reshape a list into rows of {m} columns. Fill any missing cells with {b}.
pairs|{x}, target|合計がtarget、インデックスの差が{m}以下になる異なる添字の組(i,j)をiが小さい順で返す。iはj未満。|Return all index pairs i less than j whose values sum to target with distance at most {m}. Sort by i.
scan|{x}|数列の累積和が初めて{m}を超える添字を返す。なければ-1。|Return the first index where the running sum exceeds {m}, or -1 if it never does.
pad|{x}|文字列のリストに対して、各文字列を幅{m}まで右側に{sep}を詰めて返す。|Right pad each string in a list to width {m} using {sep} and return a list.
flatten|{x}|整数のリストのリストを1段平坦化し、{m}回以上現れる数の集合を返す。|Flatten a list of integer lists one level. Return the set of numbers found at least {m} times.
combine|{x}|{sep}で区切られたキーと値の行を辞書にし、同じキーなら最後を優先、不正な行は無視する。|Parse lines of keys and values delimited by {sep} into a dict. Keep the last value for a key and ignore malformed lines.
""".strip().splitlines()


def make():
    assert len(FAMILIES) == 32
    words = "data entries tags marks costs values lines terms events parts tasks records units nums keys names".split()
    lists = "items seq values rows words numbers data lines xs records arr entries nums names pairs source".split()
    separators = ",;-:/~#@+_!=%&^?"
    for f, line in enumerate(FAMILIES):
        stem, args, ja, en = line.split("|")
        for j in range(16):
            k = (5*j+f)%16
            config = dict(x=lists[(j+3*f)%16], m=2+k, b=1+(k%5), sep=repr(separators[k]))
            name = stem + "_" + words[(3*j+f)%16]
            if j%3:
                name += "_" + str(1000+f*16+j)
            signature = f"{name}({args.format(**config)})"
            if (f+j)%2:
                question = f"Implement {signature} in Python 3. {en.format(**config)} Output only the function."
            else:
                question = f"Python 3の関数 {signature} を作ってください。{ja.format(**config)} 解説なしで関数だけ返してください。"
            yield name,question


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    names, questions = zip(*make())
    assert len(set(names))==len(set(questions))==len(questions)==512
    raw=json.dumps(questions,ensure_ascii=False,separators=(",",":")).encode()
    dst=Path(sys.argv[1])
    dst.write_bytes(raw)
    print("training",len(names),"names",len(set(names)),"questions_sha256",sha256(raw).hexdigest())
