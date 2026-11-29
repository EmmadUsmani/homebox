/* Run after rebuilding base-macos. Uses two disposable, sequentially booted VMs. */
const { spawnSync } = require("node:child_process");
const { randomBytes } = require("node:crypto");

const box = process.env.BOX || "box";
const disk = process.argv[2] || "50";
const identityFields = ["account GUID", "password digest", "hardware UUID", "RSA host key", "ECDSA host key", "Ed25519 host key"];

function run(args, capture = false, captureProgress = false) {
    const result = spawnSync(box, args, { encoding: "utf8", stdio: capture ? ["ignore", "pipe", captureProgress ? "pipe" : "inherit"] : "inherit" });
    if (result.error || result.status !== 0) {
        throw new Error(`box ${args[0]} failed${captureProgress ? ": " + (result.stderr || "").trim() : ""}`);
    }
    return captureProgress ? result.stderr : result.stdout;
}

function cloneIdentity() {
    const name = "m" + randomBytes(3).toString("hex");
    let attempted = false;
    try {
        attempted = true;
        const provision = run(["new", name, "--profile", "macos", "--disk", disk], true, true);
        if (!provision.includes("Using macOS installer checkpoint base-macos")) {
            throw new Error("expected box new to use the installed checkpoint");
        }
        const output = run(["ssh", name, "--", `
            set -eu
            dscl . -read "/Users/$(id -un)" GeneratedUID | awk '{ print $2 }'
            shasum -a 256 "$HOME/password" | awk '{ print $1 }'
            ioreg -rd1 -c IOPlatformExpertDevice | awk -F '"' '/IOPlatformUUID/ { print $4 }'
            for kind in rsa ecdsa ed25519; do
                ssh-keygen -lf "/etc/ssh/ssh_host_\${kind}_key.pub" | awk '{ print $2 }'
            done
        `], true);
        const fields = output.trim().split(/\r?\n/);
        if (fields.length !== identityFields.length || fields.some(field => !field.trim())) {
            throw new Error("the clone did not produce every identity field");
        }
        return fields;
    } finally {
        if (attempted) {
            run(["rm", name, "--force"]);
        }
    }
}

const a = cloneIdentity();
const b = cloneIdentity();
for (let i = 0; i < identityFields.length; i++) {
    if (a[i] === b[i]) {
        throw new Error(`clones share their ${identityFields[i]}`);
    }
}
console.log("PASS two checkpoint clones have distinct accounts, passwords, hardware UUIDs and SSH host keys");
