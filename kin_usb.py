"""Pi Zero W 4K 関係モデルへ構造化した事実と質問を送る。"""
import argparse
from ja.kin_data import words, label
from mac import find_port, run

def frame(facts, question):
    if not 1 <= len(facts) <= 41 or not 2 <= len(question) <= 42:
        raise ValueError("事実と質問の段数はそれぞれ1〜41です")
    ids = [x for row in facts for x in row] + [18] + question
    if len(ids) > 127:
        raise ValueError("事実数×3＋質問の段数は125以下にしてください")
    return b':' + b''.join(b'%03x' % (i+3) for i in ids) + b'\n'

def encode(facts, ask):
    rel = {v:k for k,v in label.items()}
    rows = []
    for entry in facts:
        a,t,b = entry.split(':')
        if a == b:
            raise ValueError('自己参照は扱えません')
        rows.append([words.index(a), words.index(b), rel[t]])
    start,*path = ask.split(':')
    return frame(rows, [rel[t] for t in reversed(path)] + [words.index(start)])

if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__, epilog='対象　'+' '.join(words)+'　関係　持ち主 場所 親')
    p.add_argument('facts', nargs='+', help='主体:関係:対象')
    p.add_argument('--ask', required=True, help='起点:関係:関係...')
    p.add_argument('--port')
    args = p.parse_args()
    try:
        data = encode(args.facts,args.ask)
        run(args.port or find_port(),data,kin=True)
    except (ValueError,KeyError,OSError) as e:
        p.error(str(e))
