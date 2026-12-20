from pathlib import Path
import unicodedata

DEFAULT = "むかしむかし、あるところに、"
VOCAB = Path(__file__).with_name("vocab.txt").read_text(encoding="utf-8")
WM_VOCAB = Path(__file__).with_name("wm").joinpath("vocab.txt").read_text(encoding="utf-8")
if not WM_VOCAB.startswith(VOCAB):
    raise ValueError("WhiteMatter vocabulary must preserve ja-1M token IDs")
WM_IDS = {c:i+3 for i,c in enumerate(WM_VOCAB)}
IDS = {c:i+3 for i,c in enumerate(VOCAB)}

def encode(text, *, wm=False):
    ids = WM_IDS if wm else IDS
    source = "ja/wm/vocab.txt" if wm else "ja/vocab.txt"
    text = unicodedata.normalize("NFC",text)
    unknown = ''.join(dict.fromkeys(c for c in text if c not in ids))
    if unknown:
        raise ValueError(f"日本語版の語彙にない文字 {unknown!r}。{source} の文字を使ってください。")
    if not 1 <= len(text) <= 80:
        raise ValueError("日本語の書き出しは1〜80文字です。")
    return [ids[c] for c in text]
