#!/bin/sh
# Appended to the macOS bootstrap when Xcode media is attached.
xcode_mount=/Volumes/HomeboxXcode
attempt=0
while [ ! -x "$xcode_mount/Xcode.app/Contents/Developer/usr/bin/xcodebuild" ]; do
    volume=$(diskutil list | awk '$2 == "APFS" && $3 == "Volume" && $4 == "HomeboxXcode" { print $NF; exit }')
    if [ -n "$volume" ]; then
        diskutil mount readOnly -mountPoint "$xcode_mount" "$volume"
    else
        attempt=$((attempt + 1))
        [ "$attempt" -lt 30 ] || { echo "Xcode media did not appear" >&2; exit 1; }
        sleep 1
    fi
done
mount | awk -v path="$xcode_mount" 'index($0, " on " path " (") && /read-only/ { ok = 1 } END { exit !ok }'
