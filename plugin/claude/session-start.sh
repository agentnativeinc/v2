#!/bin/sh
# Says something only inside a v2 project, so other sessions pay nothing.
[ -d .v2 ] || exit 0
echo "This folder is a v2 video project. Load the v2 skill before you change the video. After each change the user asked for: render the video, then save a version with v2, and push it if the project already has a link."
command -v v2 >/dev/null 2>&1 || echo "The v2 program is not installed on this computer; the v2 skill says how to install it."
