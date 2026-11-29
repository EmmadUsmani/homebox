# macOS installer checkpoint

On an Apple silicon Mac with Lima 2.3 or newer, initialize Homebox and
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
of the disk to compute its SHA-256. The checkpoint uses a sparse 40 GiB
disk plus the hardware model and auxiliary storage. It is captured before
guest first boot and published only after a disposable clone passes
`box doctor`. Rebuild it locally on each host.

Use `box image rm base-macos` to remove the cache. Run
`BOX=box node images/base-macos/check-clones.js` to compare identities in
two disposable clones. For the separate Xcode layer and its smoke check,
see [iOS Simulator smoke](../../smoke/ios/README.md).
