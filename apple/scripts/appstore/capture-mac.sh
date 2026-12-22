#!/bin/bash
# Captures the raw Mac App Store screenshots: the Debug Mac app's window at
# 1440x900 points, against the invented demo server (see README.md).
#
#   APP=<Debug>/Correspondent.app scripts/appstore/capture-mac.sh <serve.json> <out dir>
#
# The window is captured at the display's scale: 2880x1800 on a Retina
# display, 1440x900 on a 1x one (both sizes the App Store takes).
set -euo pipefail
serve=${1:?usage: capture-mac.sh <serve.json> <out dir>}; out=${2:?out dir}
app=${APP:?set APP to the Debug macOS Correspondent.app}
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$out"
winid=$(mktemp -d)/winid
swiftc -O "$here/winid.swift" -o "$winid"

# The demo's read state and the theme, on the server too: the app takes the
# server's preferences as they arrive.
reset() {
  python3 -I - "$serve" "$1" <<'PY'
import json, sys, urllib.request
s = json.load(open(sys.argv[1]))
def call(method, path, body=None):
    r = urllib.request.Request(s["server"] + path, method=method, data=json.dumps(body).encode() if body else None,
        headers={"Authorization": "Bearer " + s["token"], "Content-Type": "application/json", "X-Correspondent": "1"})
    return json.load(urllib.request.urlopen(r)) if method == "GET" else urllib.request.urlopen(r).read()
ids = [e["id"] for e in call("GET", "/api/v1/entries?view=all&limit=100")["entries"]]
call("POST", "/api/v1/entries/state", {"action": "unread", "ids": [i for i in ids if i not in s["read"]]})
call("POST", "/api/v1/entries/state", {"action": "read", "ids": s["read"]})
call("PUT", "/api/v1/prefs", {"theme": sys.argv[2], "markOnOpen": False})
PY
}

server=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["server"])' "$serve")
token=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["token"])' "$serve")
bin="$app/Contents/MacOS/Correspondent"

shoot() { # shoot <theme> <file>
  reset "$1"
  open -n "$app" --env CORR_SERVER="$server" --env CORR_TOKEN="$token" --env CORR_USER=reader \
    --env CORR_THEME="$1" --env CORR_OPEN_FIRST=1 --env CORR_WINDOW=1440x900
  sleep 10
  pid=$(pgrep -f "$bin" | head -1)
  # Frontmost, so the window is drawn active.
  osascript -e "tell application \"System Events\" to set frontmost of (first process whose unix id is $pid) to true" 2>/dev/null || true
  sleep 1
  read -r wid _ < <("$winid" "$pid")
  screencapture -x -o -l"$wid" "$out/$2"
  kill "$pid"
  echo "$2"
  sleep 1
}

shoot day 01-mac.png
shoot night 02-mac-night.png
