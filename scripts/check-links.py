#!/usr/bin/env python3
"""Check the relative links and anchors in a folder's Markdown files.

Every inline link [text](target) whose target is not a URL must name a file
or folder that exists, relative to the file that links to it. A #fragment
on a Markdown target, or on its own, must match one of that page's headings,
slugged as GitHub does: lowercased, punctuation removed, spaces turned into
hyphens, and -1, -2 ... added to repeated headings. Links inside code blocks
and code spans are ignored, and so are fragments on files that are not
Markdown.

Usage: python3 scripts/check-links.py [folder]
Exits 1 and lists the broken links if there are any.
"""

import os
import pathlib
import re
import sys
import urllib.parse

SKIP_DIRS = {".git", "node_modules", "results", "__pycache__"}
FENCE = re.compile(r"^\s*(```|~~~)")
HEADING = re.compile(r"^(#{1,6})\s+(.*?)\s*#*\s*$")
CODE_SPAN = re.compile(r"(`+)(.+?)\1")
LINK = re.compile(r"(?<!\!)\[(?:[^\[\]]|\[[^\]]*\])*\]\(\s*<?([^)\s>]+)>?(?:\s+\"[^\"]*\")?\s*\)")
IMAGE = re.compile(r"!\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+\"[^\"]*\")?\s*\)")
EXTERNAL = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:")


def markdown_files(root):
    for path in sorted(root.rglob("*.md")):
        if not any(part in SKIP_DIRS for part in path.relative_to(root).parts):
            yield path


def prose_lines(text):
    """Yield (line number, line) outside fenced code blocks."""
    fence = None
    for number, line in enumerate(text.splitlines(), 1):
        m = FENCE.match(line)
        if m:
            if fence is None:
                fence = m.group(1)
            elif m.group(1) == fence:
                fence = None
            continue
        if fence is None:
            yield number, line


def slug(heading):
    text = CODE_SPAN.sub(lambda m: m.group(2), heading)
    text = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", text)  # a link keeps its text
    text = re.sub(r"<[^>]+>", "", text)  # inline HTML
    text = text.strip().lower()
    text = re.sub(r"[^\w\- ]", "", text)
    return text.replace(" ", "-")


def anchors(path, cache):
    if path not in cache:
        seen, found = {}, set()
        for _, line in prose_lines(path.read_text()):
            m = HEADING.match(line)
            if not m:
                continue
            base = slug(m.group(2))
            n = seen.get(base, 0)
            seen[base] = n + 1
            found.add(base if n == 0 else f"{base}-{n}")
        cache[path] = found
    return cache[path]


def main():
    root = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ".").resolve()
    cache, problems, total = {}, [], 0
    for doc in markdown_files(root):
        for number, line in prose_lines(doc.read_text()):
            line = CODE_SPAN.sub("", line)
            for m in list(LINK.finditer(line)) + list(IMAGE.finditer(line)):
                target = m.group(1)
                if EXTERNAL.match(target):
                    continue
                total += 1
                where = f"{doc.relative_to(root)}:{number}"
                path_part, _, fragment = target.partition("#")
                path_part = urllib.parse.unquote(path_part)
                dest = (doc.parent / path_part).resolve() if path_part else doc
                if not dest.exists():
                    problems.append(f"{where}: {target}: {path_part} does not exist")
                    continue
                if fragment and dest.is_file() and dest.suffix == ".md":
                    if urllib.parse.unquote(fragment).lower() not in anchors(dest, cache):
                        problems.append(f"{where}: {target}: no heading #{fragment} in {os.path.relpath(dest, root)}")
    for p in problems:
        print(p)
    print(f"{total} links checked, {len(problems)} problem{'' if len(problems) == 1 else 's'}")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
