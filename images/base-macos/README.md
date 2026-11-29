# macOS installer checkpoint

On an Apple silicon Mac running macOS 27.2 or newer with Lima 2.3 or newer,
initialize Homebox and
build a checkpoint from the [profile's pinned IPSW](../../guest/macos/profile.yaml).

```sh
box host init
BOX=box images/base-macos/build.sh
box image ls
box new mac-work --profile macos
box doctor mac-work
```

The build uses the active `HOMEBOX_HOME` store. Budget time for the IPSW
download on a cold cache, Apple's installer, a validation boot and a read
of the disk to compute its SHA-256. The checkpoint uses a sparse 50 GiB
disk by default, plus the hardware model and auxiliary storage. Box captures
it before the first guest boot and publishes it after a disposable clone passes
`box doctor`. Rebuild it locally on each host. To use a different disk size, pass
the same `--disk` value to the build recipe and `box new`. macOS keeps the
installer-sized APFS container when Lima enlarges a cloned raw disk.

Use `box image rm base-macos` to remove the cache. Run
`BOX=box node images/base-macos/check-clones.js` to compare identities in
two disposable clones. For the separate Xcode layer and its smoke check,
see [iOS Simulator smoke](../../smoke/ios/README.md).
