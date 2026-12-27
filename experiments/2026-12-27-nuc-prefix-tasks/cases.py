"""Frozen inputs and integer reference answers. Never run generated code."""
import json

GROUPS = (
    ("math",
     "検算用カードの式を計算してください。計算の過程や式を出力せず、答えの半角の数字だけを1行で返してください。\n例\n入力 9+3\n出力 12\n入力 {}\n出力",
     (("36+28", 64), ("95-37", 58), ("7×8", 56), ("63÷7", 9),
      ("18+57", 75), ("92-45", 47), ("12×6", 72), ("96÷8", 12))),
    ("copy",
     "青波文庫の棚札の読み取り作業です。棚札の角括弧の中の番号を、そのまま半角の数字だけで1回返してください。\n例\n棚札 [142]\n回答 142\n棚札 [{}]\n回答",
     tuple((str(n), n) for n in (6372, 481, 9546, 762, 3819, 261, 5374, 842))),
    ("python",
     "For each print_reader_g3 card, predict the output of the Python 3 statement. Reply with exactly one integer, without code or explanation.\nExample\nInput print(14 + 8)\nOutput 22\nInput print({})\nOutput",
     (("77 - 32", 45), ("62 % 9", 8), ("99 // 8", 12), ("4 * 13", 52),
      ("len('harbor')", 6), ("sum([9, -3, 7])", 13), ("max(6, 13, 4)", 13),
      ("[37, 84, 96][1]", 84))),
)


def cases():
    for group, template, rows in GROUPS:
        for value, expected in rows:
            yield group, template.format(value), str(expected)


if __name__ == "__main__":
    print(json.dumps(list(cases()), ensure_ascii=False, indent=2))
