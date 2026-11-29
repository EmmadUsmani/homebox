# iOS Simulator smoke

Run on an Apple silicon Mac with Lima and macOS 27.2 or newer. Place the
signed Xcode 27.2 archive at `~/.homebox/cache/xcode/27.2/Xcode.xip`, or at
`cache/xcode/27.2/Xcode.xip` inside your configured `HOMEBOX_HOME`.

```sh
SMOKE_IOS=1 scripts/test.sh change --area ios
```

The runner builds an installer checkpoint and creates an 80 GiB macOS 27.2
clone with four CPUs and 8 GiB of RAM. Set `SMOKE_IOS_XCODE_VERSION` and
`SMOKE_IOS_XCODE_SOURCE` to supply a compatible alternative. The runner
uses `iOS.exportedBundle` or `iOS.dmg` from the versioned cache for pinned
SSH transfer. Set `SMOKE_IOS_RUNTIME` to select another exported bundle or
disk image.
With an empty runtime cache, Xcode downloads the runtime inside the guest
while signed out.

Opting in accepts the Xcode license inside the guest. The smoke builds and
signs a local SwiftUI fixture, boots an iPhone Simulator, installs and
launches the app, and checks the view's appearance log for its text.
The runner saves `ios-simulator.png` in its area results and removes the
disposable VM. The logs record when `box new` started and when the
Simulator booted.

To test an existing disposable macOS guest provisioned with `--xcode`,
run `SMOKE_IOS=1 smoke/run.sh NAME ios`. The direct runner also needs
Node.js on the host.
