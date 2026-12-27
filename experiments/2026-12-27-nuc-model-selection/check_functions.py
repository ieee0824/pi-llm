"""Check a restricted arithmetic subset of Python by inspecting syntax trees.

No eval, exec, generated imports, bytecode, attribute access or general calls.
Assignment targets are plain local names. The inputs and all values are
bounded numbers. Unsupported syntax is reported separately.
"""
import argparse
import ast
from collections import Counter
import json
import math
import operator
from pathlib import Path
import re
from statistics import median

import functions
import embedded
from capacity import MODELS, SPEED, layout
from prepare import HERE, SMALL, LARGE, digest

BINARY = {ast.Add: operator.add, ast.Sub: operator.sub, ast.Mult: operator.mul,
          ast.Div: operator.truediv, ast.FloorDiv: operator.floordiv, ast.Mod: operator.mod}
COMPARE = {ast.Lt: operator.lt, ast.Gt: operator.gt, ast.LtE: operator.le, ast.GtE: operator.ge,
           ast.Eq: operator.eq, ast.NotEq: operator.ne}
UNARY = {ast.Not: operator.not_, ast.UAdd: operator.pos, ast.USub: operator.neg}
CALLS = {"min": min, "max": max, "abs": abs, "int": int}
FENCE = re.compile(r"^```(?:python3?|py)?[ \t]*\r?\n(.*?)^[ \t]*```", re.I | re.M | re.S)


class Unsupported(Exception):
    pass


def ensure(ok, reason):
    if not ok:
        raise Unsupported(reason)


def number(x):
    ensure(type(x) in (int, bool, float) and abs(x) <= 10**12 and math.isfinite(x), "non-scalar/range")
    return x


def apply_bin(op, left, right):
    ensure(type(op) in BINARY, type(op).__name__)
    return number(BINARY[type(op)](left, right))


def value(e, env):
    if isinstance(e, ast.Constant):
        return number(e.value)
    if isinstance(e, ast.Name):
        ensure(e.id in env, "undefined variable")
        return env[e.id]
    if isinstance(e, ast.UnaryOp):
        ensure(type(e.op) in UNARY, "unary operator")
        return number(UNARY[type(e.op)](value(e.operand, env)))
    if isinstance(e, ast.BinOp):
        return apply_bin(e.op, value(e.left, env), value(e.right, env))
    if isinstance(e, ast.Compare):
        a = value(e.left, env)
        for op, b in zip(e.ops, e.comparators):
            ensure(type(op) in COMPARE, "comparison")
            x = value(b, env)
            if not COMPARE[type(op)](a, x):
                return False
            a = x
        return True
    if isinstance(e, ast.BoolOp):
        for part in e.values:
            x = value(part, env)
            if bool(x) == isinstance(e.op, ast.Or):
                return x
        return x
    if isinstance(e, ast.IfExp):
        return value(e.body if value(e.test, env) else e.orelse, env)
    if isinstance(e, ast.Call):
        ensure(isinstance(e.func, ast.Name) and e.func.id in CALLS and
               e.func.id not in env and not e.keywords, "call")
        args = [value(arg, env) for arg in e.args]
        return number(CALLS[e.func.id](*args))
    raise Unsupported(type(e).__name__)


def block(stmts, env):
    for stmt in stmts:
        if isinstance(stmt, ast.Return):
            return value(stmt.value, env)
        if isinstance(stmt, ast.If):
            branch = stmt.body if value(stmt.test, env) else stmt.orelse
            out = block(branch, env)
            if out is not None:
                return out
        elif isinstance(stmt, ast.Assign):
            ensure(len(stmt.targets) == 1 and isinstance(stmt.targets[0], ast.Name), "target")
            v = stmt.targets[0].id
            ensure(v not in CALLS, "shadowed function")
            env[v] = value(stmt.value, env)
        elif isinstance(stmt, ast.AugAssign):
            ensure(isinstance(stmt.target, ast.Name) and stmt.target.id in env, "missing local")
            v = stmt.target.id
            env[v] = apply_bin(stmt.op, env[v], value(stmt.value, env))
        else:
            raise Unsupported(type(stmt).__name__)
    return None


def function(i, text, dataset):
    fence = FENCE.search(text)
    source = (fence.group(1) if fence else text).strip()
    ensure(len(source) < 5000, "output size")
    module = ast.parse(source)
    ensure(len(module.body) == 1 and isinstance(module.body[0], ast.FunctionDef), "single function")
    f = module.body[0]
    name, params = dataset.TASKS[i-1][0][:-1].split("(")
    a = f.args
    ensure(f.name == name and not f.decorator_list, "name/decorator")
    args = a.posonlyargs + a.args
    ensure(not (a.vararg or a.kwarg or a.kwonlyargs or a.defaults) and
           len(args) == len(params.split(",")), "signature")
    ids = [x.arg for x in args]
    ensure(len(set(ids)) == len(ids) and not set(ids) & CALLS.keys(), "arguments")
    for ann in [f.returns, *(x.annotation for x in args)]:
        ensure(ann is None or isinstance(ann, ast.Name) and ann.id == "int", "annotation")
    body = f.body[1:] if ast.get_docstring(f) is not None else f.body
    return ids, body


def verify(i, text, eos, dataset=functions):
    if not eos:
        return "limit", "no EOS"
    try:
        ids, body = function(i, text, dataset)
        count = 0
        for row, expected in dataset.tests(i):
            count += 1
            result = block(body, dict(zip(ids, row)))
            if type(result) is not int or result != expected:
                return "wrong", f"args={row} expected={expected} got={result!r}"
        assert count > 0
        return "pass", f"cases={count}"
    except Unsupported as e:
        return "unsupported", str(e)
    except (SyntaxError, RecursionError):
        return "syntax", "parse failed"
    except (ArithmeticError, ValueError, TypeError) as e:
        return "wrong", type(e).__name__


def self_test():
    positive = ("abs(a-b)", "(n+8)//9", "max(-7,min(13,x))", "int(x>0 and x%4==0)",
                "(t+d)%60", "n*(n+1)//2", "11*max(0,min(n,7)-2)+6*max(n-7,0)",
                "max(0,min(b,d)-max(a,c))", "(n+5)//10*10", "(4-w)%7 or 7",
                "a+b+c-min(a,b,c)-max(a,b,c)", "(end-start)%1440")
    for i, ((sig,_), expr) in enumerate(zip(functions.TASKS, positive), 1):
        src = f"def {sig}:\n    return {expr}"
        assert verify(i, src, True)[0] == "pass", i
        assert verify(i, "```python\n"+src+"\n```", True)[0] == "pass"
        assert verify(i, src, False)[0] == "limit"
        assert verify(i, f"def {sig}: return 0", True)[0] == "wrong"
    assert verify(4, "def ferryflag_74(x): return x > 0 and x % 4 == 0", True)[0] == "wrong"
    assert verify(1, "def tidegap_31(a,b): return a.real", True)[0] == "unsupported"
    assert verify(1, "def tidegap_31(a,b): return foo(a,b)", True)[0] == "unsupported"
    assert verify(1, "def tidegap_31(a,b):\n if a>b: return a-b\n return b-a", True)[0] == "pass"
    checks = ("3*(y*width+x)", "word // 256", "44+2*frames*channels",
              "(tail-head-1)%size", "1 if mv<3100 else 0 if mv>=3300 else prev",
              "duty*255//100", "int(ms%200<70)",
              "int(start>=0 and length>=0 and start+length<=1024)")
    assert len(embedded.TASKS) == len(checks) == 8
    for i, ((sig, _), expr) in enumerate(zip(embedded.TASKS, checks), 1):
        assert verify(i, f"def {sig}: return {expr}", True, embedded)[0] == "pass", i
        assert verify(i, f"def {sig}: return 0", True, embedded)[0] == "wrong", i


def audit(folder, dataset):
    common, passed = {}, {}
    prefix = "emb" if dataset is embedded else "func"
    stats = []
    base = layout(*MODELS[0][1:])[2]
    for idx, name in enumerate((SMALL, LARGE)):
        rate = SPEED * base / layout(*MODELS[idx][1:])[2]
        rows = list(map(json.loads, (folder / f"{prefix}-{name}.jsonl").read_text().splitlines()))
        prompts = list(dataset.questions())
        assert len(rows) == len(dataset.TASKS) == len(set(prompts)) == len(prompts)
        good, counts = set(), Counter()
        sizes, closed, quick = [], [], []
        for i, (p, row) in enumerate(zip(prompts, rows), 1):
            assert row["Prompt"] == p and row["InputIDs"] and row["InputIDs"] == common.setdefault(i, row["InputIDs"])
            n = len(row["Tokens"])
            sizes.append(n)
            assert 1 <= n <= 128 and (row["EOS"] or n == 128)
            assert all((tok["ID"] in (151645, 151643)) == (j == n and row["EOS"])
                       for j, tok in enumerate(row["Tokens"], 1))
            status, detail = verify(i, row["Text"], row["EOS"], dataset)
            if status == "pass":
                good.add(i)
                if (n - 1) / rate <= 3.0:
                    quick.append(i)
            elif status == "limit" and FENCE.search(row["Text"]):
                if verify(i, row["Text"], True, dataset)[0] == "pass":
                    closed.append(i)
            counts[status] += 1
            print(name, i, dataset.TASKS[i-1][0], n, status, detail)
        passed[name] = good
        print(name, dict(counts), "ja", sum(x%2 for x in good), "en", sum(x%2==0 for x in good))
        stats.append(f"{name} inputs={sum(map(len, common.values()))} predictions={sum(sizes)} "
                     f"median={median(sizes)} range={min(sizes)}..{max(sizes)} "
                     f"limit_with_passing_block={closed} pass_with_block={len(good)+len(closed)} "
                     f"estimated_decode_at_most_3s_pass={quick} count={len(quick)}")
    print("gained", sorted(passed[LARGE]-passed[SMALL]))
    print("lost", sorted(passed[SMALL]-passed[LARGE]))
    print(*stats, sep="\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--self-test", action="store_true")
    parser.add_argument("--embedded", action="store_true", help="check the independent eight tasks")
    parser.add_argument("--folder", type=Path, default=HERE)
    args = parser.parse_args()
    assert __debug__ and digest(HERE/"functions.py") == "eca1a218fb5a1a1791dd69f7ec6acaec0f3f81432cdaab83e4b999c5fdab4345"
    assert digest(HERE/"embedded.py") == "9f5ef9c66f2b7979d1057f6bf4e723a0849f384513d592519f27bdc429a1b928"
    self_test()
    if not args.self_test:
        audit(args.folder, embedded if args.embedded else functions)
