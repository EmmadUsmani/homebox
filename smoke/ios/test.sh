#!/bin/bash
set -euo pipefail
. ../lib.sh

label='iOS Simulator boots and renders the SwiftUI smoke app'
smoke_matches "$label" || exit 0
export DEVELOPER_DIR=/Volumes/HomeboxXcode/Xcode.app/Contents/Developer
device=
bundle_id=dev.homebox.ios-smoke
bounded() { /usr/bin/perl -e 'alarm shift; exec @ARGV or die "exec: $!"' "$@"; }
sim() { bounded 45 xcrun simctl "$@"; }

cleanup() {
    status=$?
    if [ -n "$device" ]; then
        sim shutdown "$device" || true
        sim delete "$device" || status=1
    fi
    rm -rf staging
    exit "$status"
}
trap cleanup EXIT

mkdir -m 700 staging
app=staging/IOSSmoke.app
mkdir "$app"
cp Info.plist "$app/Info.plist"
bounded 120 xcrun --sdk iphonesimulator swiftc -parse-as-library -target arm64-apple-ios18.0-simulator \
    SmokeApp.swift -o "$app/IOSSmoke"
codesign --sign - "$app"

runtime_id=$(sim list runtimes | awk '/^iOS / && !/unavailable/ { id = $NF } END { print id }')
if [ -z "$runtime_id" ]; then
    fail 'No ready iOS Simulator runtime found'
    finish
fi
device=$(sim create HomeboxSmoke com.apple.CoreSimulator.SimDeviceType.iPhone-16 "$runtime_id")
bounded 180 xcrun simctl bootstatus "$device" -b
printf 'Simulator booted at epoch %s\n' "$(date +%s)"
sim install "$device" "$app"
app_log="$PWD/staging/app.log"
sim launch --stdout="$app_log" "$device" "$bundle_id"

for ((attempt=0; attempt<30; attempt++)); do
    if [ -f "$app_log" ] && grep -Fxq 'Homebox iOS smoke' "$app_log"; then
        sim io "$device" screenshot screenshot.png
        pass "$label"
        exit 0
    fi
    sleep 2
done
fail 'SwiftUI did not log its visible text'
finish
