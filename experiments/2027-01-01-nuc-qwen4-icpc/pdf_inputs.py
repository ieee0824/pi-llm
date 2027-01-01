"""Transcribe the 2025–26 domestic PDFs without reading any judge files.

Run with the directory containing 2025.pdf and 2026.pdf. Poppler's layout mode
preserves the sample table columns but flattens TeX superscripts and subscripts.
The corrections below are specific to the two PDFs and were checked against
rendered pages. No figures are sent to the text-only model.
"""

import argparse
from pathlib import Path
import re
import subprocess


def typeset(problem: str, body: str) -> str:
    """Recover math and remove floating labels from the *non-sample* text."""
    if problem == "2025A":
        body, count = re.subn(
            r"(?m)^ *(?:Xn +Xn|n\s+X +n\s+X)\s+ab\s+a=1 +b=1 *$",
            "∑_{a=1}^{n} ∑_{b=1}^{n} ab", body,
        )
        if count != 2:
            raise ValueError("2025A: missing summation")
    elif problem == "2025G":
        body = re.sub(r"(?ms)^ +H1 +H1.*?(?=^ +図 G\.1\.)", "", body)
        body = body.replace("d01", "d′_{1}").replace("d0m", "d′_{m}")
    elif problem == "2026E":
        body = re.sub(r"(?m)^ +400- +500- +600- +800- *$", "", body)
    elif problem == "2026F":
        body = re.sub(
            r"(?ms)^ +\(1,1\) +\(1,2\).*?(?=^ +図 F\.1\.)",
            "［図中の経路］(6,1) → (3,1) → (3,2) → (2,2) → (2,4) → (5,4) → (5,7) → (1,7)\n",
            body,
        )
    elif problem == "2026G":
        body = body.replace(
            "図 G.1.", "［図中の移動例］白は下、下、右、右。黒は右、上、右、上。\n図 G.1."
        ).replace("998 244 353", "998244353")
    elif problem == "2026I":
        body = body.replace("v 0", "v′")
    elif problem == "2026J":
        body = re.sub(r"(?ms)^ +y +40 +y .*?(?=^ +図 J\.1\.)", "", body)
        body = body.replace("Q0", "Q′").replace("x 1 y1", "x1 y1").replace("x n yn", "xn yn")
        body = body.replace("x01", "x′_{1}").replace("x0m", "x′_{m}")
        body = re.sub(r"ym\s+0", "y′_{m}", body.replace("y10", "y′_{1}"))

    # The only powers of ten in these statements have these exponents.
    body = re.sub(r"(?<!\d)10(18|10|[45689]|−[49])(?!\d)", r"10^{\1}", body)
    body = re.sub(r"(?m)^ *(nm|nd|sk|nuv|nf) *$", lambda m: " ".join(m[1]), body)
    body = re.sub(r"(?m)^ *\.\. *\n +\. *$", "⋮", body)
    body = re.sub(
        r"(?<![a-zA-Z])([abcdepstxyH])(i\+1|2n|[12ijn],[12ijmn]|[12ijkmnq])(?![a-zA-Z0-9])",
        r"\1_{\2}", body,
    )
    return "\n".join(" ".join(line.split()) for line in body.splitlines() if line.strip())


def extract(path: Path) -> dict[str, str]:
    pages = subprocess.check_output(
        ["pdftotext", "-enc", "UTF-8", "-layout", str(path.resolve()), "-"], text=True,
        encoding="utf-8",
    ).replace("\f", "\n")
    footer = re.compile(r"(?m)^ *The (202[56]) ICPC Asia Japan Online First-Round Contest +\d+ *$")
    years = set(footer.findall(pages))
    if len(years) != 1:
        raise ValueError(f"Unsupported contest PDF: {path}")
    year = years.pop()
    blocks = re.split(r"(?m)(?=^ *Problem [A-Z] *$)", footer.sub("", pages))
    result = {}
    for block in blocks[1:]:
        letter = block.split()[1]
        header = re.search(r"(?m)^ *Sample Input 1 +Sample Output 1 *$", block)
        if not header or letter in result:
            raise ValueError(f"{year}{letter}: unexpected sample table")
        column = header[0].index("Sample Output")
        rows, _, notes = block[header.end():].strip("\n").partition("\n\n")
        left = [row[:column].strip() for row in rows.splitlines()]
        right = [row[column:].strip() for row in rows.splitlines()]
        if not left or not all(left) or not any(right) or set(left[-1].split()) != {"0"}:
            raise ValueError(f"{year}{letter}: malformed sample data")
        parts = [
            typeset(year + letter, block[:header.start()]),
            "Sample Input 1\n" + "\n".join(left),
            "Sample Output 1\n" + "\n".join(right).rstrip(),
            notes.strip(),
        ]
        result[letter] = "\n\n".join(x for x in parts if x) + "\n"
    if "".join(result) != {"2025": "ABCDEFGHI", "2026": "ABCDEFGHIJ"}[year]:
        raise ValueError(f"Incomplete PDF: {path}")
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    root = parser.parse_args().root
    (root / "prompts").mkdir(exist_ok=True)
    for year in (2025, 2026):
        for letter, text in extract(root / f"{year}.pdf").items():
            (root / "prompts" / f"{year}{letter}.txt").write_text(text, encoding="utf-8")
