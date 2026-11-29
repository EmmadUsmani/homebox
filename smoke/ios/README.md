# iOS Simulator smoke

Run on an Apple silicon Mac with Lima and a signed Xcode source for the
macOS guest. The fixture uses an iPhone 16 and targets iOS 18 or later.
Xcode 16.2 with iOS 18.3.1 is the combination verified in the
[macOS guest spike](../../docs/spikes/macos-guests.md#ios-simulator).

```sh
SMOKE_IOS=1 scripts/test.sh change --area ios
```

The runner builds a local installer checkpoint and creates an 80 GiB clone
with four CPUs and 8 GiB of RAM. By default it builds the read-only layer
from Xcode 16.2 at `/Applications/Xcode.app`. Set
`SMOKE_IOS_XCODE_VERSION` and `SMOKE_IOS_XCODE_SOURCE` to use a different
compatible release or a signed `.xip`. Set `SMOKE_IOS_RUNTIME` to a matching
cached runtime DMG for pinned SSH transfer. Otherwise Xcode downloads the
runtime inside the guest while signed out.

Opting in accepts the Xcode license inside the guest. The smoke builds and
signs a local SwiftUI fixture, boots an iPhone Simulator, installs and
launches the app, and checks the view's appearance log for its text.
The runner saves `ios-simulator.png` in its area results and removes the
disposable VM. The logs record when `box new` started and when the
Simulator booted.

To test an existing disposable macOS guest provisioned with `--xcode`,
run `SMOKE_IOS=1 smoke/run.sh NAME ios`. The direct runner also needs
Node.js on the host.
