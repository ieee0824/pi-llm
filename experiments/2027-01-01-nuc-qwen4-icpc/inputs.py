"""Prepare Japan first-round statements separately from the judge data."""
import argparse
import hashlib
from html.parser import HTMLParser
from pathlib import Path
import re
import urllib.request
import zipfile

YEARS = {2022: 8, 2023: 8, 2024: 9, 2025: 9, 2026: 10}
PROBLEMS = [str(y) + chr(65 + i) for y, count in YEARS.items() for i in range(count)]
BASE = "https://storage.googleapis.com/files.icpc.jp/domestic{}/"
NAMES = {2025: "problems/problems_ja.pdf", 2026: "problems_ja.pdf"}


def digest(data):
    return hashlib.sha256(data).hexdigest()


class Statement(HTMLParser):
    def __init__(self):
        super().__init__()
        self.chunks = []
        self.blocks = {"p", "br", "li", "h2", "h3", "div", "tr", "pre", "blockquote", "dd", "dt"}

    def handle_starttag(self, tag, attrs):
        if tag in self.blocks:
            self.chunks.append("\n")
        if tag in ("sub", "sup", "td"):
            self.chunks.append({"sub": "_{", "sup": "^{", "td": " "}[tag])

    def handle_endtag(self, tag):
        if tag in self.blocks:
            self.chunks.append("\n")
        if tag in ("sub", "sup"):
            self.chunks.append("}")

    def handle_data(self, data):
        self.chunks.append(data)


def html(path):
    raw = path.read_text(encoding="utf-8")
    for match in re.finditer(r"<h2>Problem ([A-Z])</h2>.*?\(End of Problem \1\)", raw, re.S):
        parser = Statement()
        parser.feed(match[0].split("(End of Problem")[0])
        parser.close()
        lines = "".join(parser.chunks).splitlines()
        text = "\n".join(line.strip() for line in lines if line.strip())
        if "Sample Input" not in text or "Output for the Sample Input" not in text:
            raise ValueError(match[1])
        yield match[1], text + "\n"


def prepare(root, year, fetch):
    name = NAMES.get(year, "contest/all_ja.html")
    for remote in (name, "judgedata.zip"):
        local = root / (str(year) + Path(remote).suffix)
        if fetch and not local.exists():
            with urllib.request.urlopen(BASE.format(year) + remote, timeout=120) as response:
                local.write_bytes(response.read())
        print(local.name, digest(local.read_bytes()))
    with zipfile.ZipFile(root / f"{year}.zip") as z:
        if z.testzip() is not None:
            raise ValueError(year)
    if year < 2025:
        problems = dict(html(root / f"{year}.html"))
    else:
        from pdf_inputs import extract
        problems = extract(root / f"{year}.pdf")
    if sorted(str(year) + k for k in problems) != [k for k in PROBLEMS if k.startswith(str(year))]:
        raise ValueError((year, problems.keys()))
    for k, statement in problems.items():
        (root / "prompts" / f"{year}{k}.txt").write_text(statement, encoding="utf-8")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("years", type=int, nargs="*")
    parser.add_argument("--fetch", action="store_true")
    args = parser.parse_args()
    (args.root / "prompts").mkdir(exist_ok=True, parents=True)
    for year in args.years or YEARS:
        prepare(args.root, year, args.fetch)
