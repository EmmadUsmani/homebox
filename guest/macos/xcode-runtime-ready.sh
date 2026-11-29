#!/bin/sh
set -eu
sdk=$(xcrun --sdk iphonesimulator --show-sdk-version)
if ! xcrun simctl list runtimes | awk -v major="${sdk%%.*}" '
    $1 == "iOS" && !/unavailable/ { split($2, version, "."); if (version[1] == major) found = 1 }
    END { exit !found }
'; then
    printf 'No available iOS Simulator runtime matching SDK %s\n' "$sdk" >&2
    exit 1
fi
