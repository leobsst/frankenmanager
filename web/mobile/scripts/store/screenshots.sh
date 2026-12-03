#!/bin/bash
# All the store screenshots: screenshot build of the app, the six screens (screens.sh) on each device in both themes
# and both languages, the light/dark diagonal (mix.sh), then the hero image (hero.mjs), without alpha channel.
#
#   iOS      store/screenshots/ios/<locale>/      four simulators (capture.sh)
#   Android  store/screenshots/android/<locale>/  three emulators, 9:16 (the 10" tablet 16:9) as Google Play asks
# The folders are created when missing; each platform's previous set is replaced (git keeps it).
#
# Usage, from web/mobile: `pnpm store:screenshots [ios|android|all]` (all by default). About 15 minutes for iOS, as
# much for Android.
#
# Needs ImageMagick 7 and the Chromium of Playwright (`pnpm exec playwright install chromium`).
# - iOS: Xcode. A simulator below missing (never created, or left on an iOS runtime Xcode no longer has) is created
#   first, under the same name, on the newest iOS that its model supports.
# - Android: the Android SDK (ANDROID_HOME, by default that of Android Studio) and a JDK (JAVA_HOME, by default that of
#   Android Studio). The SDK Command-line Tools are installed when missing (android-tools.mjs), the emulators created
#   when missing, on the newest system image installed (otherwise one is installed).
# Simulators and emulators: one that exists is used, otherwise it is created. Its state is remembered, and put back
# when the script ends (or fails, or is interrupted): left running if it was, stopped if it was not (including a
# device created by the script), so that nothing keeps using the machine for nothing. An Android emulator that was
# running is stopped for the run (its screen settings change) and started again at the end.
# Leaves the native projects on the screenshot build: run `pnpm ios` / `pnpm android` before an archive.
set -euo pipefail
cd "$(dirname "$0")/../.."
HERE=scripts/store
PLATFORMS=${1:-all}
case $PLATFORMS in ios | android | all) ;; *) echo "Usage: screenshots.sh [ios|android|all]" >&2; exit 1 ;; esac
WORK=$(mktemp -d)
ios() { [ "$PLATFORMS" != android ]; }
android() { [ "$PLATFORMS" != ios ]; }
IOS_OUT=store/screenshots/ios
ANDROID_OUT=store/screenshots/android
LOCALES=(en-US fr-FR)
# The output folders, created when missing (a deleted folder no longer stops the script at the end of a long run).
OUTS=()
if ios; then OUTS+=("$IOS_OUT"); fi
if android; then OUTS+=("$ANDROID_OUT"); fi
for out in "${OUTS[@]}"; do
  for locale in "${LOCALES[@]}"; do mkdir -p "$out/$locale"; done
done

# --- State of the devices, put back when the script ends: the simulators (id) and whether each was booted before, the
# emulators (name) that were running before. Filled below, before anything starts or stops them.
IOS_IDS=(); IOS_WAS_BOOTED=()
ANDROID_WAS_RUNNING=()
restore_devices() {
  local i
  trap - EXIT INT TERM
  if ios; then
    for ((i = 0; i < ${#IOS_IDS[@]}; i++)); do
      if [ "${IOS_WAS_BOOTED[$i]}" = 1 ]; then xcrun simctl boot "${IOS_IDS[$i]}" >/dev/null 2>&1 || true
      else xcrun simctl shutdown "${IOS_IDS[$i]}" >/dev/null 2>&1 || true; fi
    done
  fi
  if android; then
    for ((i = 0; i < ${#ANDROID_WAS_RUNNING[@]}; i++)); do
      echo "Starting ${ANDROID_WAS_RUNNING[$i]} again, as it was."
      nohup "$ANDROID_HOME/emulator/emulator" -avd "${ANDROID_WAS_RUNNING[$i]}" >/dev/null 2>&1 &
      disown || true
    done
  fi
}
trap restore_devices EXIT
trap 'exit 130' INT TERM

# --- iOS: key | simulator | screen to capture (duo: the iPhone Duo, both of its screens, see duo_capture)
IOS_DEVICES=(
  "iphone63|iPhone 17 Pro|-"
  "iphone69|iPhone 17 Pro Max|-"
  "iphoneduo|iPhone Duo|duo"
  "ipad13|iPad Pro 13-inch (M5)|-"
)

# The iPhone Duo: its inner screen (unfolded), then its outer one (folded), each shot of both later put together by
# duo.mjs. It restarts in the state it was left in, and only the simulator app folds or unfolds it (no command does):
# when the screen needed is off, that app opens (DeviceHub since Xcode 27, Simulator.app before) and the script watches
# the screens until it is on (10 minutes at most, then that screen is left out), with nothing to type in the terminal.
duo_capture() {
  local id=$1 state
  # Restarted first: no alert left by an earlier run. simctl fails (exit 149: error 405) on a simulator already in the
  # state asked, which would stop the script (set -e).
  xcrun simctl shutdown "$id" 2>/dev/null || true
  xcrun simctl boot "$id" 2>/dev/null || true
  xcrun simctl bootstatus "$id" -b >/dev/null
  local i
  for i in $(seq 1 60); do duo_lit "$id" inner || duo_lit "$id" outer && break; sleep 3; done
  for state in inner outer; do
    if ! duo_lit "$id" "$state"; then
      local app
      app=$(simulator_app)
      if [ -n "$app" ]; then open "$app" --args -CurrentDeviceUDID "$id" || true; fi
      echo
      echo ">>> $([ "$state" = inner ] && echo Unfold || echo Fold) the iPhone Duo in $(basename "${app:-the simulator app}" .app): the screenshots go on once it is."
      for i in $(seq 1 200); do duo_lit "$id" "$state" && break; sleep 3; done
      if ! duo_lit "$id" "$state"; then
        echo "The $state screen of the iPhone Duo stayed off: left out." >&2
        continue
      fi
      echo "iPhone Duo $([ "$state" = inner ] && echo unfolded || echo folded)."
    fi
    FRESH=0 bash "$HERE/capture.sh" "$DUO_RAW" "$BUNDLE" "$id" "iphoneduo$state" "$state"
  done
}
# The app showing the simulators: DeviceHub since Xcode 27, Simulator.app before (nothing when neither is found).
simulator_app() {
  local dev
  dev=$(xcode-select -p)
  for app in "$dev/../Applications/DeviceHub.app" "$dev/Applications/Simulator.app"; do
    if [ -d "$app" ]; then (cd "$app" && pwd -P); return 0; fi
  done
}
# The inner (2007 × 2853, either way) or outer (1398 × 2034) screen of the iPhone Duo shows something: mean brightness
# over 2 %, the alpha channel left out (an off screen is black).
duo_lit() {
  local probe=$WORK/duo-probe.png want id
  [ "$2" = inner ] && want="2007 2853 " || want="1398 2034 "
  for id in 1 2 3 4 5 6 7 8; do
    perl -e '$p = fork // exit 1; exec @ARGV if !$p; $SIG{ALRM} = sub { kill 9, $p; exit 124 }; alarm 10; waitpid $p, 0; exit($? >> 8)' xcrun simctl io "$1" screenshot --display="$id" "$probe" >/dev/null 2>&1 || continue
    [ "$(sips -g pixelWidth -g pixelHeight "$probe" | awk '/pixel/{print $2}' | sort -n | tr '\n' ' ')" = "$want" ] || continue
    awk "BEGIN { exit !($(magick "$probe" -alpha off -format '%[fx:mean]' info:) > 0.02) }" && return 0
  done
  return 1
}

# The simulator of this id is booted.
simulator_booted() { xcrun simctl list devices | grep -F "$1" | grep -q '(Booted)'; }

# Available simulator of this name (its id), created when there is none: Xcode updates drop the simulators of the runtimes
# they remove. The model is the device type of the same name (`xcrun simctl list devicetypes`).
simulator() {
  local name=$1 id type
  id=$(xcrun simctl list devices available | grep -F "    $name (" | head -1 | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/')
  if [ -z "$id" ]; then
    type=$(xcrun simctl list devicetypes | awk -v p="$name (com.apple." 'index($0, p) == 1' | sed -E 's/.*\((com\.apple[^)]*)\)$/\1/' | head -1)
    [ -n "$type" ] || { echo "No simulator model named $name: install it in Xcode › Settings › Components." >&2; return 1; }
    id=$(xcrun simctl create "$name" "$type")
    echo "Simulator created: $name ($id)" >&2
  fi
  echo "$id"
}

# --- Android: key | emulator | width x height (portrait) | density (dpi) | orientation of the shots. Google Play takes
# 9:16 or 16:9 screenshots; the phone is a 411 dp wide screen, the 7" tablet 576 dp (the phone layout of the
# dashboard), the 10" one 1463 dp in landscape (its sidebar, the text at a readable size).
ANDROID_DEVICES=(
  "androidphone|FM_Shots_Phone|1080x1920|420|portrait"
  "androidtab7|FM_Shots_Tablet_7|1152x2048|320|portrait"
  "androidtab10|FM_Shots_Tablet_10|1440x2560|280|landscape"
)

# Emulator of this name, created when missing (from the generic Pixel profile) on the newest system image of the host's
# architecture, its screen set to the size of its row each time.
emulator_avd() {
  local avd=$1 size=$2 density=$3 orientation=$4 config
  if ! "$ANDROID_HOME/emulator/emulator" -list-avds 2>/dev/null | grep -qx "$avd"; then
    echo no | "$ANDROID_TOOLS/avdmanager" -s create avd -n "$avd" -k "$IMAGE" -d pixel >/dev/null
    echo "Emulator created: $avd ($IMAGE)" >&2
  fi
  config="${ANDROID_AVD_HOME:-$HOME/.android/avd}/$avd.avd/config.ini"
  [ -f "$config" ] || { echo "Emulator configuration not found: $config" >&2; return 1; }
  ini "$config" hw.lcd.width "${size%x*}"
  ini "$config" hw.lcd.height "${size#*x}"
  ini "$config" hw.lcd.density "$density"
  ini "$config" skin.name "$size"
  ini "$config" skin.path _no_skin
  ini "$config" showDeviceFrame no
  ini "$config" hw.initialOrientation "$orientation"
  ini "$config" hw.keyboard yes
}
# The serial (emulator-5554) of the running emulator of this name, nothing when it is not running.
emulator_serial() {
  local adb="$ANDROID_HOME/platform-tools/adb" serial
  [ -x "$adb" ] || return 0
  for serial in $("$adb" devices | awk '/^emulator-/ && $2 == "device" { print $1 }'); do
    if [ "$("$adb" -s "$serial" emu avd name 2>/dev/null | head -1 | tr -d '\r')" = "$1" ]; then echo "$serial"; return 0; fi
  done
}
# An emulator running is remembered, then stopped: its settings are written below, and the run starts its own.
stop_if_running() {
  local avd=$1 serial i
  serial=$(emulator_serial "$avd")
  [ -n "$serial" ] || return 0
  ANDROID_WAS_RUNNING+=("$avd")
  echo "Emulator $avd is running ($serial): stopped for the run, started again at the end." >&2
  "$ANDROID_HOME/platform-tools/adb" -s "$serial" emu kill >/dev/null 2>&1 || true
  for i in $(seq 1 30); do [ -z "$(emulator_serial "$avd")" ] && return 0; sleep 1; done
  echo "Emulator $avd did not stop." >&2; return 1
}

# Sets `key=value` in an emulator config.ini (replaced, or added).
ini() {
  local file=$1 key=$2 value=$3
  if grep -q "^$key *=" "$file"; then
    sed -i '' "s|^$key *=.*|$key=$value|" "$file"
  else
    echo "$key=$value" >> "$file"
  fi
}

# --- Devices first: a missing model or tool stops the script before the builds (a few minutes).
if ios; then
  for entry in "${IOS_DEVICES[@]}"; do
    IFS='|' read -r key name display <<< "$entry"
    id=$(simulator "$name") || exit 1
    IOS_IDS+=("$id")
    # Before anything boots it: a simulator just created is shut down
    if simulator_booted "$id"; then IOS_WAS_BOOTED+=(1); else IOS_WAS_BOOTED+=(0); fi
  done
fi
if android; then
  export ANDROID_HOME=${ANDROID_HOME:-$HOME/Library/Android/sdk}
  STUDIO_JDK="/Applications/Android Studio.app/Contents/jbr/Contents/Home"
  if [ -z "${JAVA_HOME:-}" ] && [ -d "$STUDIO_JDK" ]; then export JAVA_HOME=$STUDIO_JDK; fi
  [ -n "${JAVA_HOME:-}" ] || { echo "No JDK: install Android Studio, or set JAVA_HOME." >&2; exit 1; }
  ANDROID_TOOLS=$(node "$HERE/android-tools.mjs" "$ANDROID_HOME")
  export ANDROID_TOOLS
  # Newest installed system image of the host's architecture, otherwise one is installed.
  ABI=$([ "$(uname -m)" = arm64 ] && echo arm64-v8a || echo x86_64)
  IMAGE=$(cd "$ANDROID_HOME" && find system-images -mindepth 3 -maxdepth 3 -type d -name "$ABI" 2>/dev/null \
    | sort -V | tail -1 | tr '/' ';')
  if [ -z "$IMAGE" ]; then
    IMAGE="system-images;android-36;google_apis_playstore;$ABI"
    echo "Installing $IMAGE…" >&2
    yes | "$ANDROID_TOOLS/sdkmanager" --licenses >/dev/null
    "$ANDROID_TOOLS/sdkmanager" "$IMAGE" "emulator" "platform-tools" >/dev/null
  fi
  for entry in "${ANDROID_DEVICES[@]}"; do
    IFS='|' read -r key avd size density orientation <<< "$entry"
    stop_if_running "$avd" || exit 1
    emulator_avd "$avd" "$size" "$density" "$orientation" || exit 1
  done
fi

# --- Screenshot build of the web app, copied into the native projects.
pnpm build:screenshots

if ios; then
  RAW=$WORK/ios; DUO_RAW=$WORK/duo; mkdir -p "$RAW" "$DUO_RAW"
  xcodebuild -project ios/App/App.xcodeproj -scheme App -configuration Debug -destination 'generic/platform=iOS Simulator' \
    -derivedDataPath "$WORK/build" CODE_SIGNING_ALLOWED=NO build -quiet
  BUNDLE=$WORK/build/Build/Products/Debug-iphonesimulator/App.app
  for i in "${!IOS_DEVICES[@]}"; do
    IFS='|' read -r key name display <<< "${IOS_DEVICES[$i]}"
    if [ "$display" = duo ]; then duo_capture "${IOS_IDS[$i]}"
    else bash "$HERE/capture.sh" "$RAW" "$BUNDLE" "${IOS_IDS[$i]}" "$key" "$display"; fi
  done
  # The previous set goes (screens renamed or removed since), git keeps it.
  find "$IOS_OUT" -name '*.png' -delete
  bash "$HERE/mix.sh" "$RAW" "$IOS_OUT"
  node "$HERE/hero.mjs" "$RAW" "$IOS_OUT"
  # The iPhone Duo: each screen cut light/dark on its own, then both devices put together (and its hero).
  bash "$HERE/mix.sh" "$DUO_RAW" "$WORK/duo-mixed"
  node "$HERE/duo.mjs" "$WORK/duo-mixed" "$DUO_RAW" "$IOS_OUT"
fi

if android; then
  RAW=$WORK/android; mkdir -p "$RAW"
  (cd android && ./gradlew -q assembleDebug)
  APK=android/app/build/outputs/apk/debug/app-debug.apk
  for entry in "${ANDROID_DEVICES[@]}"; do
    IFS='|' read -r key avd size density orientation <<< "$entry"
    ORIENTATION=$orientation bash "$HERE/capture-android.sh" "$RAW" "$APK" "$avd" "$key"
  done
  find "$ANDROID_OUT" -name '*.png' -delete
  bash "$HERE/mix.sh" "$RAW" "$ANDROID_OUT"
  node "$HERE/hero.mjs" "$RAW" "$ANDROID_OUT"
fi

# No alpha channel: App Store Connect refuses it (the images are opaque, ImageMagick and Chromium still write RGBA).
shopt -s nullglob
OUTPUTS=(store/screenshots/*/*/*.png)
[ ${#OUTPUTS[@]} -eq 0 ] || magick mogrify -background white -alpha remove -alpha off "${OUTPUTS[@]}"
echo "Raw shots kept in $WORK"
