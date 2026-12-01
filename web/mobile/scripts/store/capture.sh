#!/bin/bash
# Store screenshots of one simulator, from the demo of the screenshot build (`pnpm build:screenshots`, see the README):
# each screen in light then in dark, in English then in French, as <out>/<lang>_<device key>_<NN>_<name>_<theme>.png.
# The simulator is restarted first (a system alert left by an earlier run, such as the notification prompt of a normal
# build, would cover the shots), then the app installed again: default preferences, no instance but the demo.
#
# Usage: capture.sh <out dir> <App.app built for the simulator> <device id> <device key> <display> [screens...]
#   display: - for the only screen; on the iPhone Duo, inner (unfolded) or outer (folded), found by their size.
#   FRESH=0 keeps the simulator running as it is (the iPhone Duo folded by hand in DeviceHub, Simulator.app before Xcode 27).
set -u
OUT=$1; BUNDLE=$2; DEV=$3; KEY=$4; DISPLAY_ARG=$5; shift 5
# shellcheck source=screens.sh
. "$(dirname "$0")/screens.sh"
ONLY="${*:-$SCREENS}"
APP=$(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' "$BUNDLE/Info.plist")
N=$(( $(date +%s) % 100000 ))

if [ "${FRESH:-1}" = 1 ]; then xcrun simctl shutdown "$DEV" 2>/dev/null; fi
xcrun simctl boot "$DEV" 2>/dev/null; xcrun simctl bootstatus "$DEV" -b >/dev/null

# Screen number of the iPhone Duo's inner (2007 × 2853) or outer (1398 × 2034) screen: the numbers change from one
# simulator to another, so each one is tried (10 s at most: some never answer) and recognised by its size.
display_id() {
  local want probe=$(mktemp -t fm-screen) id size
  [ "$1" = inner ] && want="2007 2853" || want="1398 2034"
  for id in 1 2 3 4 5 6 7 8; do
    perl -e '$p = fork // exit 1; exec @ARGV if !$p; $SIG{ALRM} = sub { kill 9, $p; exit 124 }; alarm 10; waitpid $p, 0; exit($? >> 8)' xcrun simctl io "$DEV" screenshot --display="$id" "$probe" >/dev/null 2>&1 || continue
    size=$(sips -g pixelWidth -g pixelHeight "$probe" | awk '/pixel/{print $2}' | sort -n | tr '\n' ' ')
    if [ "$size" = "$want " ]; then echo "$id"; return 0; fi
  done
  return 1
}
case $DISPLAY_ARG in
  -) DISPLAY_N=- ;;
  # Retried while the device boots (its screens answer only then), two minutes at most.
  inner | outer)
    for i in $(seq 1 40); do DISPLAY_N=$(display_id "$DISPLAY_ARG") && break; sleep 3; done
    [ -n "${DISPLAY_N:-}" ] || { echo "No $DISPLAY_ARG screen on $DEV." >&2; exit 1; } ;;
  *) DISPLAY_N=$DISPLAY_ARG ;;
esac

shot() {
  if [ "$DISPLAY_N" = - ]; then xcrun simctl io "$DEV" screenshot "$1" >/dev/null 2>&1
  else xcrun simctl io "$DEV" screenshot --display="$DISPLAY_N" "$1" >/dev/null 2>&1; fi
}
# The screen shows something (bootstatus answers while the Apple logo is still there; a folded iPhone Duo leaves its
# inner screen black): mean brightness over 2 %, the alpha channel left out. Two minutes at most.
probe=$(mktemp -t fm-lit)
for i in $(seq 1 60); do
  shot "$probe"
  awk "BEGIN { exit !($(magick "$probe" -alpha off -format '%[fx:mean]' info: 2>/dev/null || echo 0) > 0.02) }" && break
  [ "$i" = 60 ] && { echo "The $DISPLAY_ARG screen of $DEV stays black." >&2; exit 1; }
  sleep 2
done

xcrun simctl uninstall "$DEV" "$APP" 2>/dev/null
xcrun simctl install "$DEV" "$BUNDLE"
xcrun simctl status_bar "$DEV" override --time 9:41 --batteryState charged --batteryLevel 100 \
  --cellularMode active --cellularBars 4 --wifiMode active --wifiBars 3 --dataNetwork wifi
xcrun simctl ui "$DEV" appearance light

for lang in en fr; do
  if [ $lang = en ]; then LOC=en_US; else LOC=fr_FR; fi
  xcrun simctl terminate "$DEV" "$APP" 2>/dev/null
  xcrun simctl launch "$DEV" "$APP" -AppleLanguages "($lang)" -AppleLocale "$LOC" >/dev/null
  sleep 8
  for s in $ONLY; do
    screen "$s" "$lang" || exit 1
    N=$((N + 1))
    xcrun simctl spawn "$DEV" defaults write "$APP" CapacitorStorage.fm-screenshot "frankenmanager://$LINK&n=$N"
    sleep "$WAIT"
    shot "$OUT/${lang}_${KEY}_${s}_${NAME}_light.png"
    xcrun simctl ui "$DEV" appearance dark
    sleep 2
    shot "$OUT/${lang}_${KEY}_${s}_${NAME}_dark.png"
    xcrun simctl ui "$DEV" appearance light
    sleep 1.5
  done
done
echo "done $KEY"
