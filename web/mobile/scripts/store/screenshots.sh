#!/bin/bash
# All the store screenshots (store/screenshots/): screenshot build of the app for the simulator, the six screens on
# the four simulators in both themes and both languages (capture.sh), the light/dark diagonal (mix.sh), then the hero
# image (hero.mjs). Run from web/mobile: `pnpm store:screenshots`. About 15 minutes.
#
# Needs Xcode, ImageMagick 7 and the Chromium of Playwright (`pnpm exec playwright install chromium`). A simulator
# below missing (never created, or left on an iOS runtime Xcode no longer has) is created first, under the same name,
# on the newest iOS that its model supports. Leaves the iOS project on the screenshot build: run
# `pnpm ios` before an archive.
set -euo pipefail
cd "$(dirname "$0")/../.."
HERE=scripts/store
WORK=$(mktemp -d)
RAW=$WORK/raw; mkdir -p "$RAW"

# key | simulator | screen to capture (1: the folded screen of the iPhone Duo)
DEVICES=(
  "iphone63|iPhone 17 Pro|-"
  "iphone69|iPhone 17 Pro Max|-"
  "iphoneduo|iPhone Duo|1"
  "ipad13|iPad Pro 13-inch (M5)|-"
)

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

# The simulators first: a missing model stops the script before the build (a few minutes).
IDS=()
for entry in "${DEVICES[@]}"; do
  IFS='|' read -r key name display <<< "$entry"
  id=$(simulator "$name") || exit 1
  IDS+=("$id")
done

pnpm build:screenshots
xcodebuild -project ios/App/App.xcodeproj -scheme App -configuration Debug -destination 'generic/platform=iOS Simulator' \
  -derivedDataPath "$WORK/build" CODE_SIGNING_ALLOWED=NO build -quiet
BUNDLE=$WORK/build/Build/Products/Debug-iphonesimulator/App.app

for i in "${!DEVICES[@]}"; do
  IFS='|' read -r key name display <<< "${DEVICES[$i]}"
  bash "$HERE/capture.sh" "$RAW" "$BUNDLE" "${IDS[$i]}" "$key" "$display"
done

bash "$HERE/mix.sh" "$RAW" store/screenshots
node "$HERE/hero.mjs" "$RAW" store/screenshots
echo "Raw shots kept in $RAW"
