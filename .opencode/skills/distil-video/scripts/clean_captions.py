#!/usr/bin/env python3
"""Turn YouTube auto-caption VTT into a deduplicated, timestamped transcript.

YouTube rolls captions: each cue repeats the previous line and adds a few words.
Joining cues naively triples the text, so this merges by overlap and keeps only
the new suffix, grouped into short timestamped paragraphs.

Usage: clean_captions.py FILE.vtt [FILE.vtt ...]
Writes <name>.ts.txt next to each input.
"""

import html
import pathlib
import re
import sys


def merge(acc: str, text: str) -> str:
    if not acc:
        return text
    if acc.endswith(text) or text in acc:
        return acc
    for k in range(min(len(acc), len(text)), 0, -1):
        if acc.endswith(text[:k]):
            return acc + text[k:]
    return acc + " " + text


def seconds(stamp: str) -> int:
    h, m, s = stamp.split(":")
    return int(h) * 3600 + int(m) * 60 + int(float(s.replace(",", ".")))


def cues(path: pathlib.Path):
    """Return [(start_seconds, cue_text)] for one VTT file."""
    blocks = []
    current = None
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        if "-->" in line:
            current = {"start": line.strip().split(" ")[0], "lines": []}
            blocks.append(current)
            continue
        if current is None or not line.strip():
            continue
        if line.startswith(("WEBVTT", "Kind:", "Language:", "NOTE")):
            continue
        text = re.sub(r"<[^>]+>", "", line)
        text = html.unescape(text).strip()
        if text:
            current["lines"].append(text)
    return [(seconds(b["start"]), " ".join(b["lines"])) for b in blocks]


def clean(path: pathlib.Path) -> pathlib.Path:
    acc = ""
    out = []
    for start, text in cues(path):
        if not text:
            continue
        merged = merge(acc, text)
        if merged == acc:
            continue
        new = merged[len(acc):].strip() if merged.startswith(acc) else merged
        if new:
            out.append((start, new))
        acc = merged

    name = path.name
    for suffix in (".en-orig.vtt", ".en.vtt", ".vtt"):
        if name.endswith(suffix):
            name = name[: -len(suffix)]
            break
    dest = path.with_name(name + ".ts.txt")

    # Group the short caption fragments into readable lines, keeping the first
    # timestamp of each group. A gap of more than a few seconds starts a new line.
    groups = []
    start, last, buf = 0, 0, []
    for t, text in out:
        if buf and (sum(len(x.split()) for x in buf) >= 24 or t - last > 3):
            groups.append((start, " ".join(buf)))
            buf = []
        if not buf:
            start = t
        buf.append(text)
        last = t
    if buf:
        groups.append((start, " ".join(buf)))

    with dest.open("w", encoding="utf-8") as f:
        for start, text in groups:
            f.write(f"[{start // 3600:02d}:{(start % 3600) // 60:02d}:{start % 60:02d}] {text}\n")
    words = sum(len(t.split()) for _, t in groups)
    print(f"{dest}  {len(groups)} lines  {words} words")
    return dest


def main(args):
    if not args:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    files = []
    for arg in args:
        p = pathlib.Path(arg)
        if p.is_dir():
            files.extend(sorted(p.glob("*.vtt")))
        elif p.suffix == ".vtt":
            files.append(p)
        else:
            print(f"skip, not a vtt: {p}", file=sys.stderr)
    if not files:
        print("no vtt files found", file=sys.stderr)
        return 1

    # Prefer the original track when both it and a translation were downloaded.
    originals = {p.name.replace(".en-orig.vtt", ""): p for p in files if p.name.endswith(".en-orig.vtt")}
    if originals:
        files = [p for p in files if not (p.name.endswith(".en.vtt") and p.name.replace(".en.vtt", "") in originals)]

    for path in files:
        clean(path)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
