"""Estimate overlap of a split up projection on previously recorded profiles."""
import csv
import itertools
from pathlib import Path
import re
import tarfile

ROOT = Path(__file__).resolve().parent
DATA = ROOT.parent / "2026-12-26-qwen-15tps-plan"
BASE = (1, .01, .75)
VARIANTS = [(0, 0)] + [(f, y) for f in (1536, 3072)
                       for y in (f, f + 192, f + 384, 4608)]


def check_dependencies(split, ready):
    # Rows are independent, same mapping at both positions. No reassociation.
    if not split:
        return
    state = [0] * 4608
    for start, end, operation in ((0, ready, 0), (0, split, 1),
                                  (ready, 4608, 0), (split, 4608, 1)):
        for row in range(start, end):
            assert state[row] == operation
            state[row] += 1
    assert set(state) == {2}


def load():
    profiles = {}
    answers = {}
    for run in (1, 2):
        with tarfile.open(DATA / 'device' / f'time{run}-profile.tar.gz') as archive:
            for opt, question in itertools.product('AD', range(1, 5)):
                lines = archive.extractfile(f'{question}-{opt}.log').read().decode().splitlines()
                stats, = [x for x in lines if x.startswith('STATS ')]
                s = {key: int(value) for key, value in re.findall(r'(\w+)=(\d+)', stats)}
                tokens = [tuple(x.split()[1:6]) for x in lines if x.startswith('TOKEN ')]
                assert answers.setdefault((opt, question), tokens) == tokens
                assert all(len(t) == 5 for t in tokens) and len(tokens) == s['tokens']
                s['steps'] = len(tokens) - 1
                assert s['f020'] == 24 * (s['steps'] - s['proposed'] - s['verified'])
                assert s['f120'] == 24 * s['proposed']
                profiles[opt, run, question] = s
    with (DATA / 'tables/phases.tsv').open() as table:
        for row in csv.DictReader(table, delimiter='\t'):
            if row['part'] != 'up':
                continue
            samples = [s for (opt, _, _), s in profiles.items() if opt == row['opt']]
            key = 'f' + str(int(row['width']) - 1) + '2'
            jobs = sum(s[key+'0'] for s in samples)
            assert jobs == int(row['jobs'])
            for i, field in enumerate(('prepare', 'parallel', 'wait', 'collect'), 1):
                ms = sum(s[key+str(i)] for s in samples) * .024 / jobs
                assert abs(ms - float(row[field+'_ms_call'])) < .000006
    return profiles


def benefit(s, width, variant, factors):
    if not variant[0]:
        return 0
    f, y = (rows / 4608 for rows in variant)
    h, b, r = factors
    p, a, w, c = [s[f'f{width-1}2{i}'] for i in range(1, 5)]
    g = a + w
    first = max(g * f * (1+b), a*y)
    second = max(g * (1-f) * (1+b), a * (1-y) + c*f*r)
    return g + c*f*r - h*p - first - second


def summarize(opt, schedule, factors):
    samples = {(run, q): s for (name, run, q), s in profiles.items() if name == opt}
    delta = {k: sum(benefit(s, w, v, factors) for w, v in enumerate(schedule, 1))
             for k, s in samples.items()}

    def ratio(run=0, omit=0):
        keys = [k for k in samples if (not run or k[0] == run) and k[1] != omit]
        return 100 * sum(delta[k] for k in keys) / sum(samples[k]['decode_us'] for k in keys)

    n = sum(s['steps'] for s in samples.values())
    us = sum(s['decode_us'] for s in samples.values())
    saved = sum(delta.values())
    leave_out = [ratio(omit=i) for i in range(1, 5)]
    return [opt, *schedule[0], *schedule[1], *factors, n, us / n / 1000,
            saved / n / 1000, ratio(), ratio(1), ratio(2), min(leave_out), max(leave_out),
            n * 1e6 / (us - saved)]


def write(name, rows):
    with (ROOT / name).open('w') as output:
        table = csv.writer(output, delimiter='\t', lineterminator='\n')
        table.writerow('opt split1 ready1 split2 ready2 h b r steps base_ms saved_ms saved_pct run1_pct run2_pct omit_min_pct omit_max_pct estimated_tok_s'.split())
        for row in rows:
            table.writerow([f'{v:.6f}' if isinstance(v, float) else v for v in row])


if __name__ == '__main__':
    for variant in VARIANTS:
        check_dependencies(*variant)
    profiles = load()
    choices = list(itertools.product(VARIANTS, repeat=2))
    best = max(choices, key=lambda x: round(summarize('D', x, BASE)[11], 9))
    write('choices.tsv', (summarize(o, x, BASE) for o in 'DA' for x in choices))
    grid = list(itertools.product((.5, 1, 1.5), (0., .01, .02, .04), (.5, .75, 1)))
    write('sensitivity.tsv', (summarize(o, x, p) for o in 'DA' for x in choices for p in grid))
    write('selected.tsv', (summarize(o, best, p) for o in 'DA' for p in grid))
    for opt in 'DA':
        print(summarize(opt, best, BASE))
