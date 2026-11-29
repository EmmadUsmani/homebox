#!/bin/sh
set -eu
dir=$(mktemp -d "${TMPDIR:-/tmp}/homebox-runtime.XXXXXX")
trap 'rm -rf "$dir"' EXIT
case "${1:?missing cache format}" in
    bundle)
        mkdir "$dir/iOS.exportedBundle"
        tar -xf - -C "$dir/iOS.exportedBundle"
        xcodebuild -importPlatform "$dir/iOS.exportedBundle"
        ;;
    dmg)
        cat > "$dir/iOS.dmg"
        xcrun simctl runtime add "$dir/iOS.dmg" --move
        ;;
    *)
        printf 'Unknown Simulator cache format: %s\n' "$1" >&2
        exit 1
        ;;
esac
