#!/usr/bin/env python3
"""Check that every excerpt in the rulebook still matches the example.

An excerpt is a fenced code block whose preceding line names its source in
backticks, for example `example/orders/internal/service/order.go`. A line that
holds only an omission marker (// ..., -- ..., # ... or <!-- ... -->) splits
the excerpt into chunks. Each chunk must appear in the named file as consecutive lines, ignoring
indentation and blank lines, and the chunks must appear in order.

Usage: python3 scripts/check-excerpts.py [rulebook-folder]
Exits 1 and lists the mismatches if any excerpt has drifted.
"""

import pathlib
import re
import sys

SOURCE = re.compile(r"^`(example/[^`]+)`$")
FENCE = re.compile(r"^```")
MARKERS = {"// ...", "-- ...", "# ...", "<!-- ... -->"}


def normalize(lines):
    return [line.strip() for line in lines if line.strip()]


def find(haystack, needle, start):
    """Index of needle as a contiguous run in haystack at or after start, or -1."""
    for i in range(start, len(haystack) - len(needle) + 1):
        if haystack[i : i + len(needle)] == needle:
            return i
    return -1


def excerpts(doc):
    """Yield (line number, source path, excerpt lines) for each sourced fence."""
    lines = doc.read_text().splitlines()
    i = 0
    while i < len(lines):
        m = SOURCE.match(lines[i])
        if not m:
            i += 1
            continue
        start = i + 1
        while start < len(lines) and not lines[start].strip():
            start += 1
        if start == len(lines) or not FENCE.match(lines[start]):
            yield i + 1, m.group(1), None
            i += 1
            continue
        end = start + 1
        while end < len(lines) and not FENCE.match(lines[end]):
            end += 1
        yield i + 1, m.group(1), lines[start + 1 : end]
        i = end + 1


def chunks(body):
    current = []
    for line in body:
        if line.strip() in MARKERS:
            if current:
                yield current
            current = []
        else:
            current.append(line)
    if current:
        yield current


def main():
    root = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ".")
    docs = sorted(root.glob("*.md")) + sorted(root.glob("references/*.md"))
    total, problems = 0, []
    for doc in docs:
        for lineno, source, body in excerpts(doc):
            total += 1
            where = f"{doc.relative_to(root)}:{lineno}"
            if body is None:
                problems.append(f"{where}: no code block follows the source line for {source}")
                continue
            path = root / source
            if not path.is_file():
                problems.append(f"{where}: {source} does not exist")
                continue
            text = normalize(path.read_text().splitlines())
            pos = 0
            for chunk in chunks(body):
                want = normalize(chunk)
                if not want:
                    continue
                at = find(text, want, pos)
                if at < 0:
                    anywhere = find(text, want, 0)
                    reason = "out of order" if anywhere >= 0 else "not found"
                    problems.append(f"{where}: chunk starting {want[0]!r} {reason} in {source}")
                    continue
                pos = at + len(want)
    for p in problems:
        print(p)
    print(f"{total} excerpts checked, {len(problems)} problem{'' if len(problems) == 1 else 's'}")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
