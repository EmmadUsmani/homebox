#!/bin/sh
set -eu
dir=$(mktemp -d "${TMPDIR:-/tmp}/homebox-runtime.XXXXXX")
trap 'rm -rf "$dir"' EXIT
cat > "$dir/iOS.dmg"
xcrun simctl runtime add "$dir/iOS.dmg" --move
