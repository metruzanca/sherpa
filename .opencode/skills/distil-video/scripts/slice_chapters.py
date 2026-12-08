#!/usr/bin/env python3
"""Split a timestamped transcript into chapter files.

Usage: slice_chapters.py TRANSCRIPT.ts.txt CHAPTERS.json OUTDIR

CHAPTERS.json is the output of:
  yt-dlp --skip-download --print "%(chapters)j" URL

It may be a JSON list, "NA", "null", or empty. Without chapters the script exits
non-zero and tells you to segment manually, because topic boundaries in a stream
are not machine-detectable.
"""

import json
import pathlib
import re
import sys


def hhmmss(seconds: float) -> str:
    s = int(seconds)
    return f"{s // 3600:02d}:{(s % 3600) // 60:02d}:{s % 60:02d}"


def slug(text: str, limit: int = 48) -> str:
    text = re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")
    return (text[:limit].strip("-") or "chapter")


def load_chapters(path: pathlib.Path):
    raw = path.read_text(encoding="utf-8").strip()
    if raw in ("", "NA", "null", "None"):
        return []
    try:
        data = json.loads(raw)
    except json.JSONDecodeError:
        return []
    if not isinstance(data, list):
        return []
    out = []
    for item in data:
        if not isinstance(item, dict):
            continue
        start = item.get("start_time")
        if start is None:
            continue
        out.append(
            {
                "start": float(start),
                "end": float(item["end_time"]) if item.get("end_time") is not None else None,
                "title": str(item.get("title") or "chapter"),
            }
        )
    out.sort(key=lambda c: c["start"])
    for i, chapter in enumerate(out):
        if chapter["end"] is None:
            chapter["end"] = out[i + 1]["start"] if i + 1 < len(out) else float("inf")
    return out


def main(args):
    if len(args) != 3:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    transcript = pathlib.Path(args[0])
    chapters = load_chapters(pathlib.Path(args[1]))
    outdir = pathlib.Path(args[2])

    if not chapters:
        print("no chapters in this video; segment by topic shift instead", file=sys.stderr)
        return 1

    outdir.mkdir(parents=True, exist_ok=True)
    lines = transcript.read_text(encoding="utf-8").splitlines()
    for i, chapter in enumerate(chapters, start=1):
        start = hhmmss(chapter["start"])
        end = "99:00:00" if chapter["end"] == float("inf") else hhmmss(chapter["end"])
        picked = [ln for ln in lines if ln[1:9] >= start and ln[1:9] < end]
        name = f"{i:02d}-{slug(chapter['title'])}.txt"
        dest = outdir / name
        dest.write_text("\n".join(picked) + ("\n" if picked else ""), encoding="utf-8")
        words = sum(len(ln.split()) for ln in picked)
        print(f"{dest}  {len(picked)} lines  {words} words  [{start}-{end}] {chapter['title']}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
