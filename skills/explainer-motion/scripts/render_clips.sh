#!/usr/bin/env bash
# Build every clip in <clips_dir> and render the ones that changed, a few at a time.
# usage: render_clips.sh <clips_dir> <gfx_out_dir> [fps=30] [jobs=3]
# A clip re-renders only when its source, a shared _*.js/_*.css, or the kit is newer than its .mov.
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
clips="$1"; out="$2"; fps="${3:-30}"; jobs="${4:-3}"
dist="$out/.dist"
mkdir -p "$out" "$dist"
python3 "$here/engine/build.py" "$dist" "$clips"/*.html >/dev/null
newest_shared=$(ls -t "$clips"/_* "$here"/engine/kit.* "$here"/engine/motion.js 2>/dev/null | head -1)
todo=()
for src in "$clips"/[!_]*.html; do
  name=$(basename "$src" .html)
  mov="$out/$name.mov"
  if [ ! -f "$mov" ] || [ "$src" -nt "$mov" ] || [ "$newest_shared" -nt "$mov" ]; then todo+=("$name"); fi
done
[ ${#todo[@]} -eq 0 ] && { echo "all clips up to date"; exit 0; }
echo "rendering ${#todo[@]} clip(s), $jobs at a time: ${todo[*]}"
printf '%s\n' "${todo[@]}" | xargs -P "$jobs" -I{} sh -c "node '$here/engine/render.js' '$dist/{}.html' '$out/{}.mov.tmp.mov' $fps && mv '$out/{}.mov.tmp.mov' '$out/{}.mov'"
