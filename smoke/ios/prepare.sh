#!/bin/sh
set -eu
. "$(dirname "$0")/../lib.sh"

if [ "${SMOKE_IOS:-0}" != 1 ]; then
    skip 'iOS Simulator: set SMOKE_IOS=1 to opt in and accept the Xcode license in the guest'
    exit 77
fi
if ! smoke_matches 'iOS Simulator boots and renders the SwiftUI smoke app'; then
    exit 77
fi
if [ "$(uname -s)" != Darwin ] || [ "$(uname -m)" != arm64 ]; then
    skip 'iOS Simulator: requires an Apple silicon Mac host'
    exit 77
fi
guest_os=$("$BOX" ssh "$SMOKE_VM" -- 'uname -s')
if [ "$guest_os" != Darwin ]; then
    skip 'iOS Simulator: requires a macOS guest'
    exit 77
fi

if ! "$BOX" ssh "$SMOKE_VM" -- 'test -x /Volumes/HomeboxXcode/Xcode.app/Contents/Developer/usr/bin/xcodebuild'; then
    fail 'Create the smoke VM with box new --profile macos --xcode VERSION'
    finish
fi
