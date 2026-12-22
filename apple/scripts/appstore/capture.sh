#!/bin/bash
# Captures the raw App Store screenshots from a simulator, against the
# invented demo server (ui/scripts/screenshots.mjs --serve, see README.md).
#
#   scripts/appstore/capture.sh <serve.json> <simulator udid> <out dir> phone|ipad [shot...]
#
# Uses a Debug simulator build (CORR_* launch environment, DEBUG only).
# Raw PNGs at native size go to <out dir>; frame.mjs frames them.
set -euo pipefail
serve=${1:?usage: capture.sh <serve.json> <sim> <out dir> phone|ipad [shot...]}
sim=${2:?simulator}; out=${3:?out dir}; kind=${4:?phone or ipad}; shift 4
app=${APP:?set APP to the Debug-iphonesimulator Correspondent.app}
id=org.arenzana.correspondent
mkdir -p "$out"
server=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["server"])' "$serve")
token=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["token"])' "$serve")

xcrun simctl boot "$sim" 2>/dev/null || true
xcrun simctl bootstatus "$sim" -b > /dev/null
xcrun simctl install "$sim" "$app"
xcrun simctl status_bar "$sim" override --time 9:41 --dataNetwork wifi --wifiMode active --wifiBars 3 \
  --cellularMode active --cellularBars 4 --batteryState charged --batteryLevel 100

# Opening an article reads it: every shot starts from the demo's own state
# (serve.json's "read"; everything else unread).
reset() {
  python3 -I - "$serve" <<'PY'
import json, sys, urllib.request
s = json.load(open(sys.argv[1]))
def call(method, path, body=None):
    r = urllib.request.Request(s["server"] + path, method=method, data=json.dumps(body).encode() if body else None,
        headers={"Authorization": "Bearer " + s["token"], "Content-Type": "application/json", "X-Correspondent": "1"})
    return json.load(urllib.request.urlopen(r)) if method == "GET" else urllib.request.urlopen(r).read()
ids = [e["id"] for e in call("GET", "/api/v1/entries?view=all&limit=100")["entries"]]
call("POST", "/api/v1/entries/state", {"action": "unread", "ids": [i for i in ids if i not in s["read"]]})
call("POST", "/api/v1/entries/state", {"action": "read", "ids": s["read"]})
PY
}

# launch <appearance> [VAR=value...]: a fresh start, signed in to the demo server.
launch() {
  reset
  xcrun simctl ui "$sim" appearance "$1"; shift
  xcrun simctl terminate "$sim" "$id" 2>/dev/null || true
  env SIMCTL_CHILD_CORR_SERVER="$server" SIMCTL_CHILD_CORR_TOKEN="$token" SIMCTL_CHILD_CORR_USER=reader \
    $(for v in "$@"; do printf 'SIMCTL_CHILD_%s ' "$v"; done) \
    xcrun simctl launch "$sim" "$id" > /dev/null
}

shoot() { sleep "${2:-5}"; xcrun simctl io "$sim" screenshot --type=png "$out/$1" > /dev/null 2>&1; echo "$1"; }

if [ "$kind" = phone ]; then
  for s in ${*:-1 2 3 4 5 6 7 8}; do
    case $s in
      1) launch light CORR_THEME=day; shoot 01-unread.png ;;
      2) launch light CORR_THEME=day CORR_OPEN_FIRST=1; shoot 02-article.png 6 ;;
      3) launch light CORR_THEME=day CORR_TAB=feeds; shoot 03-feeds.png ;;
      4) launch light CORR_THEME=day CORR_MANAGE=1; shoot 04-subscriptions.png 6 ;;
      5) launch dark CORR_THEME=night CORR_OPEN_FIRST=1; shoot 05-night.png 10 ;;
      6) launch light CORR_THEME=day CORR_TAB=settings; shoot 06-settings.png ;;
      7) launch light CORR_THEME=day "CORR_SOURCE=folder:Design"; shoot 07-folder.png 6 ;;
      8) launch light CORR_THEME=day CORR_TAB=search CORR_QUERY=type; shoot 08-search.png 7 ;;
    esac
  done
else
  launch light CORR_THEME=day CORR_OPEN_FIRST=1; shoot 01-ipad.png 7
  launch dark CORR_THEME=night CORR_OPEN_FIRST=1; shoot 02-ipad-night.png 10
fi
xcrun simctl ui "$sim" appearance light
