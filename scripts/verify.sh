#!/bin/sh
# Drive a real v2 binary in a throwaway home and record what it did, for the verification skill
# (.claude/skills/verify-v2). Every command needs V2_VERIFY_DIR: a new scratch folder outside the repo.
#
#   scripts/verify.sh build                     build the page and the binary into $V2_VERIFY_DIR/bin/v2
#   scripts/verify.sh doctor                    check this setup is safe and worth driving; changes nothing
#   scripts/verify.sh run <dir> <v2 args...>    run v2 in <dir>, isolated, and log it to the transcript
#   scripts/verify.sh snap <dir> <label>        record the project's versions, git state and file hashes
#   scripts/verify.sh same <label> <label>      compare two snaps' files; exit 0 only if identical
#   scripts/verify.sh stop                      stop every v2 that run started and that is still running
#   scripts/verify.sh clean                     stop, then remove the home, projects and binary; keep evidence
#
# V2_BIN runs another binary (a release, say) through the same isolation. V2_SERVER and V2_SITE choose
# the backend: unset, v2 talks to production, so this script points offline commands at a dead local
# address and refuses network commands unless V2_SERVER names a non-production backend.
set -eu

# canon prints path $1 absolute, with symlinks resolved in the part that exists.
canon() {
  p=$1
  case "$p" in /*) ;; *) p=$(pwd)/$p ;; esac
  rest=
  while [ ! -d "$p" ]; do
    rest=/$(basename "$p")$rest
    p=$(dirname "$p")
  done
  printf '%s%s\n' "$(cd "$p" && pwd -P)" "$rest"
}

# host prints the lower-case host of URL $1, without scheme, user, port, path or spaces.
host() {
  printf '%s' "$1" | tr -d '[:space:]' | tr '[:upper:]' '[:lower:]' |
    sed 's|^[a-z0-9+.-]*://||; s|[/?#].*||; s|^.*@||; s|:[0-9]*$||; s|\.$||'
}

repo=$(cd "$(dirname "$0")/.." && pwd -P)
: "${V2_VERIFY_DIR:?set V2_VERIFY_DIR to a new scratch folder outside the repo}"
V2_VERIFY_DIR=$(canon "$V2_VERIFY_DIR")
case "$V2_VERIFY_DIR/" in
"$repo"/* | */../* | */./*)
  echo "V2_VERIFY_DIR is inside the repo, or not a plain path; use a new folder outside the repo" >&2
  exit 1
  ;;
esac
marker=$V2_VERIFY_DIR/.v2-verify # made with the folder, so clean only ever removes what this script made
bin=${V2_BIN:-$V2_VERIFY_DIR/bin/v2}
home=$V2_VERIFY_DIR/home
evidence=$V2_VERIFY_DIR/evidence
transcript=$evidence/transcript.txt
running=$V2_VERIFY_DIR/running
offline=http://127.0.0.1:9 # nothing listens here, so a stray call fails at once
production=$(sed -n 's/^[[:space:]]*defaultServer[[:space:]]*=[[:space:]]*"\(.*\)"/\1/p' "$repo/cmd/v2/api.go")

# ours is true when V2_VERIFY_DIR is free for this script: made by it, missing, or empty.
ours() {
  [ -f "$marker" ] || [ ! -e "$V2_VERIFY_DIR" ] || [ -z "$(/bin/ls -A "$V2_VERIFY_DIR")" ]
}

claim() {
  ours || {
    echo "V2_VERIFY_DIR has files this script didn't make; use a new folder" >&2
    exit 1
  }
  mkdir -p "$V2_VERIFY_DIR"
  : >"$marker"
}

# network_ok fails unless V2_SERVER is set to a backend that is neither production nor the offline address.
network_ok() {
  [ -n "${V2_SERVER:-}" ] && [ -n "$(host "$V2_SERVER")" ] && [ -n "$production" ] &&
    [ "$(host "$V2_SERVER")" != "$(host "$production")" ] && [ "$(printf '%s' "$V2_SERVER" | sed 's#/*$##')" != "$offline" ]
}

# hashes prints a sha256 for every file in the project but git's and v2's own folders, then its links
# and executable files, which a content hash misses.
hashes() {
  if command -v sha256sum >/dev/null; then set -- "$1" sha256sum; else set -- "$1" shasum -a 256; fi
  hdir=$1
  shift
  (
    cd "$hdir"
    find . -type f ! -path './.git/*' ! -path './.v2/*' -exec "$@" {} + | sort -k 2
    find . -type l ! -path './.git/*' ! -path './.v2/*' | sort | while IFS= read -r l; do
      echo "link $l -> $(readlink "$l")"
    done
    find . -type f -perm -100 ! -path './.git/*' ! -path './.v2/*' | sort | sed 's/^/executable /'
  )
}

stop() {
  [ -d "$running" ] || return 0
  for f in "$running"/*; do
    [ -f "$f" ] || continue
    kill "$(cat "$f")" 2>/dev/null && echo "stopped v2 process $(cat "$f")"
    rm -f "$f"
  done
}

cmd=${1:-}
[ $# -gt 0 ] && shift
case "$cmd" in
build)
  claim
  [ -f "$repo/cmd/v2/dist/index.html" ] || (cd "$repo/web" && npm ci && npm run build)
  mkdir -p "$V2_VERIFY_DIR/bin"
  (cd "$repo" && go build -o "$V2_VERIFY_DIR/bin/v2" ./cmd/v2)
  echo "built $V2_VERIFY_DIR/bin/v2"
  ;;
doctor)
  bad=0
  if ours; then echo "ok   V2_VERIFY_DIR $V2_VERIFY_DIR"; else
    echo "FAIL V2_VERIFY_DIR has files this script didn't make; use a new folder"
    bad=1
  fi
  if [ ! -x "$bin" ]; then
    echo "FAIL no binary at $bin; run scripts/verify.sh build"
    bad=1
  elif ver=$("$bin" --version 2>&1); then echo "ok   binary $bin: $ver"; else
    echo "FAIL $bin doesn't run: $ver"
    bad=1
  fi
  for tool in git ffmpeg ffprobe; do
    if command -v "$tool" >/dev/null; then echo "ok   $tool"; else
      echo "FAIL $tool is not on PATH"
      bad=1
    fi
  done
  [ -n "$production" ] || {
    echo "FAIL can't read the production backend from cmd/v2/api.go"
    bad=1
  }
  echo "ok   home $home (your own v2 login is never read)"
  echo "ok   evidence $evidence"
  if network_ok; then
    echo "ok   V2_SERVER is set and is not production: login, push, clone, publish, unpublish, folders, comments, people, review, propose and logout allowed"
  elif [ -z "${V2_SERVER:-}" ]; then
    echo "ok   V2_SERVER unset: offline commands only (init, save, log, restore, import, diff --no-open; branch, switch, sync and merge before a push)"
  elif [ "$(printf '%s' "$V2_SERVER" | sed 's#/*$##')" = "$offline" ]; then
    echo "ok   V2_SERVER is the offline address: offline commands only (init, save, log, restore, import, diff --no-open; branch, switch, sync and merge before a push)"
  else
    echo "FAIL V2_SERVER is the production backend; unset it, or use a non-production one from a maintainer"
    bad=1
  fi
  exit "$bad"
  ;;
run)
  [ $# -ge 2 ] || {
    echo "usage: scripts/verify.sh run <dir> <v2 args...>" >&2
    exit 2
  }
  dir=$1
  shift
  case "$1" in
  login | logout | push | clone | publish | unpublish | folders | comments | people | review | propose | update)
    network_ok || {
      echo "refused: v2 $1 talks to the backend; set V2_SERVER to a non-production backend first" >&2
      exit 1
    }
    server=$V2_SERVER
    ;;
  *)
    if network_ok; then server=$V2_SERVER; else server=$offline; fi
    ;;
  esac
  site=${V2_SITE:-$server}
  claim
  mkdir -p "$home" "$evidence" "$running" "$V2_VERIFY_DIR/nobrowser" "$dir"
  # login and diff open a link in the browser; these stubs note it in evidence/opened.txt instead.
  for name in open xdg-open; do
    # shellcheck disable=SC2016 # the stub's own $1, not this script's
    printf '#!/bin/sh\necho "$1" >> "%s/opened.txt"\n' "$evidence" >"$V2_VERIFY_DIR/nobrowser/$name"
    chmod +x "$V2_VERIFY_DIR/nobrowser/$name"
  done
  status=$V2_VERIFY_DIR/.status.$$
  printf '\n$ (cd %s && v2' "$dir" >>"$transcript"
  for arg; do
    case $arg in
    '' | *[!A-Za-z0-9_./:=@-]*) printf " '%s'" "$arg" ;;
    *) printf ' %s' "$arg" ;;
    esac
  done >>"$transcript"
  echo ")" >>"$transcript"
  {
    (
      cd "$dir"
      unset XDG_CONFIG_HOME
      HOME=$home GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 \
        GIT_AUTHOR_NAME=verify GIT_AUTHOR_EMAIL=verify@example.com \
        GIT_COMMITTER_NAME=verify GIT_COMMITTER_EMAIL=verify@example.com \
        PATH=$V2_VERIFY_DIR/nobrowser:$PATH V2_SERVER=$server V2_SITE=$site \
        "$bin" "$@" 2>&1 &
      pid=$!
      echo "$pid" >"$running/$pid" # so stop can end a login or diff that is still waiting
      if wait "$pid"; then code=0; else code=$?; fi
      rm -f "$running/$pid"
      echo "$code" >"$status"
      echo "exit $code" # here, not after the pipe, so the transcript gets it even if this script was killed
    )
  } | tee -a "$transcript"
  code=$(cat "$status")
  rm -f "$status"
  exit "$code"
  ;;
snap)
  [ $# -eq 2 ] || {
    echo "usage: scripts/verify.sh snap <dir> <label>" >&2
    exit 2
  }
  claim
  mkdir -p "$evidence"
  out=$evidence/$2.txt
  {
    echo "# $2: $1"
    echo "## git tag"
    git -C "$1" tag --list 'v*' --sort=version:refname
    echo "## git log"
    git -C "$1" log --format='%h %s' 2>/dev/null || echo "(no commits)"
    echo "## git status"
    git -C "$1" status --porcelain
    echo "## .v2"
    (cd "$1/.v2" && find . -maxdepth 1 | sort)
    echo "## .v2/assets.json"
    cat "$1/.v2/assets.json"
    echo "## files"
    hashes "$1"
  } >"$out"
  hashes "$1" >"$evidence/$2.hashes"
  echo "wrote $out and $evidence/$2.hashes"
  ;;
same)
  [ $# -eq 2 ] || {
    echo "usage: scripts/verify.sh same <label> <label>" >&2
    exit 2
  }
  claim
  mkdir -p "$evidence"
  printf '\n$ diff evidence/%s.hashes evidence/%s.hashes\n' "$1" "$2" >>"$transcript"
  if out=$(diff "$evidence/$1.hashes" "$evidence/$2.hashes" 2>&1); then
    code=0
    out="identical: $1 and $2"
  else
    code=$?
  fi
  echo "$out" | tee -a "$transcript"
  echo "exit $code" | tee -a "$transcript"
  exit "$code"
  ;;
stop)
  stop
  ;;
clean)
  [ -f "$marker" ] || {
    echo "nothing to clean: $V2_VERIFY_DIR wasn't made by this script" >&2
    exit 1
  }
  stop
  [ ! -d "$V2_VERIFY_DIR/home-e2e" ] || chmod -R u+w "$V2_VERIFY_DIR/home-e2e" # Go makes its module files read-only
  rm -rf "$home" "$running" "${V2_VERIFY_DIR:?}"/.status.* "${V2_VERIFY_DIR:?}/nobrowser" "${V2_VERIFY_DIR:?}/work" "${V2_VERIFY_DIR:?}/bin" "${V2_VERIFY_DIR:?}/home-e2e"
  echo "removed the home, work/ and bin/; evidence kept in $evidence"
  ;;
*)
  sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
  ;;
esac
