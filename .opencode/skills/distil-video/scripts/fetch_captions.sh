#!/usr/bin/env bash
# Fetch metadata and auto-captions for a YouTube video or live stream.
# Usage: fetch_captions.sh URL [OUTDIR]
set -u

url=${1:-}
if [ -z "$url" ]; then
  echo "usage: $0 URL [OUTDIR]" >&2
  exit 2
fi

# The default client is tried first; the ios client with no format check is the
# fallback for rate limits and bot checks.
run_ytdlp() {
  yt-dlp "$@" 2>/dev/null && return 0
  yt-dlp --extractor-args "youtube:player_client=ios" \
    --ignore-no-formats-error "$@" 2>/dev/null
}

id=$(run_ytdlp --skip-download --print "%(id)s" "$url" | tail -n 1)
if [ -z "$id" ]; then
  echo "cannot read video id from $url" >&2
  exit 1
fi

out=${2:-/tmp/opencode/video/$id}
mkdir -p "$out"

echo "$id" > "$out/id.txt"
run_ytdlp --skip-download \
  --print "%(id)s|%(title)s|%(duration)s|%(live_status)s|%(upload_date)s" \
  "$url" > "$out/meta.txt" || true
run_ytdlp --skip-download --print "%(chapters)j" "$url" > "$out/chapters.json" || true
run_ytdlp --skip-download --print "%(description)s" "$url" > "$out/description.txt" || true
run_ytdlp --skip-download --list-subs "$url" > "$out/subs.txt" 2>&1 || true

run_ytdlp --skip-download --write-auto-subs --write-subs \
  --sub-langs "en-orig" --sub-format vtt \
  -o "$out/%(id)s.%(ext)s" "$url" || true

count=$(find "$out" -name '*.vtt' -size +1k | wc -l | tr -d ' ')
if [ "$count" -eq 0 ]; then
  # Some videos only expose the translated English track.
  run_ytdlp --skip-download --write-auto-subs --write-subs \
    --sub-langs "en" --sub-format vtt \
    -o "$out/%(id)s.%(ext)s" "$url" || true
  count=$(find "$out" -name '*.vtt' -size +1k | wc -l | tr -d ' ')
fi
if [ "$count" -eq 0 ]; then
  echo "no captions downloaded for $id" >&2
  echo "check $out/subs.txt, then retry with --sleep-requests 2" >&2
  exit 1
fi

echo "captions:"
find "$out" -name '*.vtt' -size +1k -print
echo "output: $out"
