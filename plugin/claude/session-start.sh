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

if [ -f "$login_file" ]; then
  printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$ctx"
else
  printf '{"systemMessage":"v2: not signed in. Run /v2:login to sign in.","hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$ctx"
fi
