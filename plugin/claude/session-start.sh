#!/bin/sh
# SessionStart hook for Claude Code: remind Claude about the v2 skill, and show
# a quiet user-facing sign-in notice only while v2 has no local login file yet.
set -eu

if [ "$(uname -s)" = "Darwin" ]; then
  login_file="${HOME:-}/Library/Application Support/v2/login.json"
else
  login_file="${XDG_CONFIG_HOME:-${HOME:-}/.config}/v2/login.json"
fi

ctx="If this session makes or edits a video, load the v2 skill first and follow it. Otherwise ignore this and do not mention v2."

project=$PWD
while [ "$project" != / ] && [ ! -d "$project/.v2" ]; do project=$(dirname "$project"); done
if [ ! -d "$project/.v2" ]; then
  # Quotes, backslashes and control characters are dropped from file names because ctx goes into the JSON below unescaped.
  videos=$(find . -maxdepth 2 \( -name node_modules -o -name .git \) -prune -o -type f \( -iname '*.mp4' -o -iname '*.mov' -o -iname '*.m4v' -o -iname '*.webm' \) -print 2>/dev/null | head -3 | sed 's|^\./||' | tr '\n' ' ' | tr -d '\000-\037"\134')
  if [ -n "$videos" ]; then
    ctx="$ctx v2 has not saved these videos here: ${videos% }. If this session changes or re-renders one of them, save it with v2 first, in the folder the v2 skill picks, so the original becomes v1."
  fi
fi

if [ -f "$login_file" ]; then
  printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$ctx"
else
  printf '{"systemMessage":"v2: not signed in. Run /v2:login.","hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$ctx"
fi
