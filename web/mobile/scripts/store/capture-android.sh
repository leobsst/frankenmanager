#!/bin/bash
# Store screenshots of one Android emulator, from the demo of the screenshot build (APK of `vite build --mode
# screenshots`, see the README): each screen in light then in dark, in English then in French, as
# <out>/<lang>_<device key>_<NN>_<name>_<theme>.png, like capture.sh on iOS. The emulator starts without a window, the
# app is installed again (default preferences), the status bar is frozen (demo mode: 9:41, full battery and signal).
#
# The screens are opened by their demo link, sent to the app as an explicit intent (whatever links its manifest
# declares), with the language and the theme of the shot: the system dark mode does not reach the WebView reliably.
# The dark half is taken on the same screen as the light one: its link only changes the theme (`stay`).
#
# Usage: capture-android.sh <out dir> <apk> <avd name> <device key> [screens...]
#   SDK (ANDROID_HOME) and command-line tools (ANDROID_TOOLS, their bin directory) come from screenshots.sh, and the
#   orientation of the shots (ORIENTATION: portrait by default, or landscape).
set -u
OUT=$1; APK=$2; AVD=$3; KEY=$4; shift 4
# shellcheck source=screens.sh
. "$(dirname "$0")/screens.sh"
ONLY="${*:-$SCREENS}"
SDK=${ANDROID_HOME:?}
PORT=5580; SERIAL=emulator-$PORT
adb() { "$SDK/platform-tools/adb" -s "$SERIAL" "$@"; }
PKG=$("${ANDROID_TOOLS:?}/apkanalyzer" manifest application-id "$APK")
# The activity keeps the package of the code, whatever the id of the installed app (ANDROID_APPLICATION_ID).
ACTIVITY="$PKG/dev.frankenmanager.mobile.MainActivity"
N=$(( $(date +%s) % 100000 ))

# The GPU of the Mac (host): the software one (swiftshader_indirect, EMULATOR_GPU to choose) left tiles of the previous
# scroll position in the page after a smooth scroll (the form of "Add a project" drawn twice on the 7" tablet).
"$SDK/emulator/emulator" -avd "$AVD" -port $PORT -no-window -no-audio -no-boot-anim -no-snapshot \
  -gpu "${EMULATOR_GPU:-host}" >/dev/null 2>&1 &
EMULATOR=$!
trap 'adb emu kill >/dev/null 2>&1; wait $EMULATOR 2>/dev/null' EXIT
adb wait-for-device
until [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ]; do sleep 2; done

# Orientation of the series, without auto-rotation (1: a quarter turn, landscape). Set again before each screen: the
# system may put it back to portrait a few seconds after its boot.
ROTATION=$([ "${ORIENTATION:-portrait}" = landscape ] && echo 1 || echo 0)
orient() {
  adb shell settings put system accelerometer_rotation 0
  adb shell settings put system user_rotation $ROTATION
  adb shell cmd window user-rotation lock $ROTATION >/dev/null 2>&1 || true
}
orient

adb uninstall "$PKG" >/dev/null 2>&1
adb install -r "$APK" >/dev/null || { echo "Install failed: $APK on $AVD" >&2; exit 1; }

# Status bar of the store: 9:41, full battery, Wi-Fi only (no mobile network), no notification icon.
adb shell settings put global sysui_demo_allowed 1
demo() { adb shell am broadcast -a com.android.systemui.demo -e command "$@" >/dev/null; }
demo enter
demo clock -e hhmm 0941
demo battery -e level 100 -e plugged false
demo network -e wifi show -e level 4 -e fully true
demo network -e mobile hide
demo notifications -e visible false

shot() { adb exec-out screencap -p > "$OUT/${lang}_${KEY}_${s}_${NAME}_$1.png"; }
# Sends a demo link to the app: the screen's link in light, then `stay` in dark (same screen, same scroll position,
# only the theme changes). The app is already open: the intent reaches it (am warns that no activity was started,
# which is the point).
open_link() {
  orient
  N=$((N + 1))
  adb shell "am start -a android.intent.action.VIEW -n $ACTIVITY -d 'frankenmanager://$1&lang=$lang&theme=$2&n=$N'" >/dev/null 2>&1
}

for lang in en fr; do
  if [ $lang = en ]; then LOCALE=en-US; else LOCALE=fr-FR; fi
  # Language of the app itself (Android 13+), the interface following the link.
  adb shell cmd locale set-app-locales "$PKG" --locales "$LOCALE" >/dev/null 2>&1 || true
  adb shell cmd uimode night no >/dev/null
  adb shell am force-stop "$PKG"
  adb shell am start -n "$ACTIVITY" >/dev/null
  sleep 12
  orient
  for s in $ONLY; do
    screen "$s" "$lang" || exit 1
    open_link "$LINK" light
    sleep "$WAIT"
    shot light
    # The system bars follow the dark mode of the system, the page the theme of the link.
    adb shell cmd uimode night yes >/dev/null
    open_link "demo/?stay=1" dark
    sleep 2
    shot dark
    adb shell cmd uimode night no >/dev/null
    sleep 1.5
  done
done
echo "done $KEY"
